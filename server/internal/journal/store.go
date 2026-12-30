// Package journal persists opaque events. Producers supply all journal destinations.
package journal

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schema string

//go:embed receipts.sql
var receiptsSchema string

const (
	DefaultLimit = 100
	MaxLimit     = 1000
	appID        = 1280657996
)

var (
	ErrInvalid = errors.New("invalid journal configuration")
	ErrStale   = errors.New("limits changed by another client")
	ErrConfirm = errors.New("confirm lower limits")
)

type Event struct {
	At      time.Time `json:"at"`
	Source  string    `json:"source"`
	Code    string    `json:"code"`
	Level   string    `json:"level"`
	Message string    `json:"message,omitempty"`
}

type Record struct {
	Event
	Targets []string
}

type Page struct {
	Revision uint64  `json:"revision"`
	Limit    int     `json:"limit"`
	Events   []Event `json:"events"`
}

type Config struct {
	Version uint64         `json:"version"`
	Limits  map[string]int `json:"limits"`
}

type metadata struct {
	Config
	revisions map[string]uint64
}

type Store struct {
	db    *sql.DB
	write sync.Mutex
	meta  atomic.Pointer[metadata] // immutable, published only after COMMIT
}

func validLimit(n int) bool { return n >= 1 && n <= MaxLimit }

// Open owns one local database. Defaults apply only to a newly created journal.
func Open(path string, defaults map[string]int) (*Store, error) {
	if path == "" || len(defaults) == 0 {
		return nil, ErrInvalid
	}
	for name, n := range defaults {
		if name == "" || !validLimit(n) {
			return nil, ErrInvalid
		}
	}
	dsn := ":memory:"
	if path != ":memory:" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
		dsn = u.String()
	}
	db, err := sql.Open("sqlite3", dsn+"?_foreign_keys=on&_busy_timeout=750&_synchronous=EXTRA&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db}
	if err := s.initialize(defaults, path == ":memory:"); err != nil {
		db.Close()
		return nil, fmt.Errorf("open journals: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) initialize(defaults map[string]int, memory bool) error {
	var app, version, count int
	if err := s.db.QueryRow("PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_schema").Scan(&count); err != nil {
		return err
	}
	fresh := app == 0 && version == 0 && count == 0
	if !fresh && (app != appID || (version != 1 && version != 2)) {
		return fmt.Errorf("unexpected database application=%d schema=%d", app, version)
	}
	var mode, check string
	if err := s.db.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		return err
	}
	if !memory && mode != "delete" {
		return fmt.Errorf("unexpected journal mode %s", mode)
	}
	for key, want := range map[string]int{"foreign_keys": 1, "synchronous": 3, "busy_timeout": 750} {
		var got int
		if err := s.db.QueryRow("PRAGMA "+key).Scan(&got); err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s=%d, want %d", key, got, want)
		}
	}
	if err := s.db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("quick_check: %s", check)
	}
	return s.transaction(func(tx *sql.Tx) error {
		if fresh {
			if _, err := tx.Exec(schema); err != nil {
				return err
			}
		}
		if fresh || version == 1 {
			if _, err := tx.Exec(receiptsSchema); err != nil { return err }
		}
		var broken int
		if err := tx.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil {
			return err
		}
		if broken != 0 {
			return errors.New("broken journal references")
		}
		for name, n := range defaults {
			if _, err := tx.Exec("INSERT INTO journals(name,capacity) VALUES(?,?) ON CONFLICT(name) DO NOTHING", name, n); err != nil {
				return err
			}
		}
		if err := tx.QueryRow("SELECT count(*) FROM journals").Scan(&count); err != nil {
			return err
		}
		if count != len(defaults) {
			return errors.New("unexpected journal names")
		}
		return nil
	})
}

func (s *Store) transaction(fn func(*sql.Tx) error) error {
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	meta, err := readMetadata(tx)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.meta.Store(meta)
	return nil
}

func readMetadata(tx *sql.Tx) (*metadata, error) {
	rows, err := tx.Query("SELECT name,capacity,revision,config_version FROM journals")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := &metadata{Config: Config{Limits: make(map[string]int)}, revisions: make(map[string]uint64)}
	for rows.Next() {
		var name string
		var limit int
		var revision, version uint64
		if err := rows.Scan(&name, &limit, &revision, &version); err != nil {
			return nil, err
		}
		m.Version = max(m.Version, version)
		m.Limits[name], m.revisions[name] = limit, revision
	}
	return m, rows.Err()
}

func (s *Store) Revision(name string) uint64 { return s.meta.Load().revisions[name] }

func (s *Store) Config() Config {
	m := s.meta.Load()
	return Config{Version: m.Version, Limits: maps.Clone(m.Limits)}
}

// One SELECT keeps the rows, capacity and revision in the same read snapshot.
func (s *Store) Read(name string) (Page, error) {
	rows, err := s.db.Query(`
		SELECT j.capacity, j.revision, e.at_us, e.source, e.code, e.level, e.message
		FROM journals j LEFT JOIN journal_entries x ON x.journal = j.name
		LEFT JOIN events e ON e.id = x.event_id WHERE j.name = ?
		ORDER BY x.event_id DESC`, name)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	p := Page{Events: []Event{}}
	for rows.Next() {
		var at sql.NullInt64
		var source, code, level, message sql.NullString
		if err := rows.Scan(&p.Limit, &p.Revision, &at, &source, &code, &level, &message); err != nil {
			return Page{}, err
		}
		if at.Valid {
			p.Events = append(p.Events, Event{At: time.UnixMicro(at.Int64), Source: source.String,
				Code: code.String, Level: level.String, Message: message.String})
		}
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if p.Limit == 0 {
		return Page{}, sql.ErrNoRows
	}
	return p, nil
}

// The composite primary key supports a reverse range scan per journal.
// The trigger drops the event only after the last membership is removed.
func trim(tx *sql.Tx, name string) error {
	_, err := tx.Exec(`DELETE FROM journal_entries WHERE journal=?1 AND event_id <= (
		SELECT event_id FROM journal_entries WHERE journal=?1 ORDER BY event_id DESC
		LIMIT 1 OFFSET (SELECT capacity FROM journals WHERE name=?1))`, name)
	return err
}

func insert(tx *sql.Tx, r Record) error {
	if r.At.IsZero() || len(r.Targets) == 0 || r.Source == "" || len(r.Source) > 64 ||
		r.Code == "" || len(r.Code) > 96 || r.Level == "" || len(r.Level) > 24 ||
		len(r.Message) > 1024 || !utf8.ValidString(r.Message) || !utf8.ValidString(r.Code) ||
		!utf8.ValidString(r.Source) || !utf8.ValidString(r.Level) {
		return errors.New("invalid event envelope")
	}
	result, err := tx.Exec("INSERT INTO events(at_us,source,code,level,message) VALUES(?,?,?,?,?)",
		r.At.UnixMicro(), r.Source, r.Code, r.Level, r.Message)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	for _, name := range r.Targets {
		if _, err := tx.Exec("INSERT INTO journal_entries(journal,event_id) VALUES(?,?)", name, id); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE journals SET revision=revision+1 WHERE name=?", name); err != nil {
			return err
		}
		if err := trim(tx, name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Append(records ...Record) error {
	if len(records) == 0 {
		return nil
	}
	return s.transaction(func(tx *sql.Tx) error {
		for _, r := range records {
			if err := insert(tx, r); err != nil {
				return err
			}
		}
		return nil
	})
}

// Update all limits and the caller's audit entry atomically.
func (s *Store) SetLimits(next Config, confirmed bool, audit Record) error {
	return s.transaction(func(tx *sql.Tx) error {
		current, err := readMetadata(tx)
		if err != nil {
			return err
		}
		if next.Version != current.Version {
			return ErrStale
		}
		if len(next.Limits) != len(current.Limits) {
			return ErrInvalid
		}
		if maps.Equal(next.Limits, current.Limits) {
			return nil
		}
		reduced := false
		for name, old := range current.Limits {
			n := next.Limits[name]
			if !validLimit(n) {
				return ErrInvalid
			}
			reduced = reduced || n < old
		}
		if reduced && !confirmed {
			return ErrConfirm
		}
		for name, old := range current.Limits {
			n := next.Limits[name]
			if n == old {
				continue
			}
			if _, err := tx.Exec("UPDATE journals SET capacity=?,config_version=?,revision=revision+1 WHERE name=?", n, current.Version+1, name); err != nil {
				return err
			}
			if n < old {
				if err := trim(tx, name); err != nil {
					return err
				}
			}
		}
		return insert(tx, audit)
	})
}
