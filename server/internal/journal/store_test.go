package journal

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func sample(i int, names ...string) Record {
	return Record{Event: Event{
		At: time.Unix(2000-int64(i), 123000), Source: "custom", Level: "notice",
		Code: fmt.Sprintf("unknown_firmware_code_%d", i), Message: "Параметр <test>",
	}, Targets: names}
}

func mustRead(t *testing.T, s *Store, name string) Page {
	t.Helper()
	p, err := s.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func checkDB(t *testing.T, s *Store, count int) {
	t.Helper()
	var got, broken int
	var ok string
	if err := s.db.QueryRow("PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
		t.Fatalf("integrity: %q, %v", ok, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken > 0 {
		t.Fatalf("references: %d, %v", broken, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM events").Scan(&got); err != nil || got != count {
		t.Fatalf("events: %d vs %d, %v", got, count, err)
	}
}

func TestPersistenceRetentionAndSharedMembership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "данные ?#1", "events.sqlite3")
	defaults := map[string]int{"a": 2, "b": 3}
	s, err := Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0077 != 0 {
		t.Fatalf("file permissions: %v %v", st, err)
	}
	var version string
	if err := s.db.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil || version != "3.55.0" {
		t.Fatalf("expected bundled SQLite 3.55.0, got %q: %v", version, err)
	}
	if err := s.Append(sample(0, "a", "b"), sample(1, "a"), sample(2, "a", "b")); err != nil {
		t.Fatal(err)
	}
	checkDB(t, s, 3)
	a, b := mustRead(t, s, "a"), mustRead(t, s, "b")
	if a.Revision != 3 || b.Revision != 2 || len(a.Events) != 2 || len(b.Events) != 2 ||
		a.Events[0].Code != sample(2).Code || b.Events[1].Code != sample(0).Code ||
		!b.Events[1].At.Equal(sample(0).At) || b.Events[1].Message != sample(0).Message {
		t.Fatalf("membership or order (including clock step): %+v %+v", a, b)
	}
	old := s.Config()
	next := s.Config()
	next.Limits["a"] = 1
	next.Limits["b"] = 2
	if err := s.SetLimits(next, false, sample(3, "b")); !errors.Is(err, ErrConfirm) {
		t.Fatalf("unconfirmed reduction: %v", err)
	}
	if err := s.SetLimits(next, true, sample(3, "b")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLimits(old, true, sample(4, "b")); !errors.Is(err, ErrStale) {
		t.Fatalf("stale write: %v", err)
	}
	checkDB(t, s, 2)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, defaults)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if c := s.Config(); !maps.Equal(c.Limits, next.Limits) || c.Version != old.Version+1 ||
		len(mustRead(t, s, "a").Events) != 1 || mustRead(t, s, "b").Events[0].Code != sample(3).Code || s.Revision("a") != 4 {
		t.Fatalf("restart did not preserve settings or events: %+v", c)
	}
	if err := s.Append(sample(4, "b"), sample(5, "b")); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, s, "a").Events[0].Code != sample(2).Code {
		t.Fatal("other journal evicted this journal's retained event")
	}
	checkDB(t, s, 3)
}

func TestAtomicRollbackAndLimitValidation(t *testing.T) {
	s, err := Open(":memory:", map[string]int{"one": 1})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Append(sample(1, "one"), sample(2, "one", "unknown")); err == nil {
		t.Fatal("invalid destination accepted")
	}
	if s.Revision("one") != 0 || len(mustRead(t, s, "one").Events) != 0 {
		t.Fatal("partially committed batch")
	}
	for _, n := range []int{0, -1, 1001} {
		c := s.Config()
		c.Limits["one"] = n
		if err := s.SetLimits(c, true, sample(1, "one")); !errors.Is(err, ErrInvalid) {
			t.Fatalf("limit %d: %v", n, err)
		}
	}
	c := s.Config()
	c.Limits["one"] = MaxLimit
	if err := s.SetLimits(c, true, sample(1, "unknown")); err == nil || s.Config().Limits["one"] != 1 {
		t.Fatal("failed audit must roll back config")
	}
	checkDB(t, s, 0)
	if err := s.SetLimits(c, false, sample(1, "one")); err != nil || s.Config().Limits["one"] != MaxLimit {
		t.Fatal("upper bound should be accepted", err)
	}
	if err := s.SetLimits(s.Config(), false, sample(2, "one")); err != nil || s.Revision("one") != 2 {
		t.Fatal("unchanged config should be a no-op", err)
	}
}

func TestConcurrentWritersAndReaders(t *testing.T) {
	s, err := Open(":memory:", map[string]int{"all": 7})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 25 {
				if err := s.Append(sample(i*25+j, "all")); err != nil {
					t.Error(err)
					return
				}
				p, err := s.Read("all")
				if err != nil || len(p.Events) > 7 || s.Revision("all") == 0 {
					t.Errorf("inconsistent read: %+v %v", p, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if s.Revision("all") != 100 {
		t.Fatal("missing commits")
	}
	checkDB(t, s, 7)
}

func TestRejectUnrelatedAndFutureDatabases(t *testing.T) {
	for _, stmt := range []string{"CREATE TABLE other(id INTEGER)", "PRAGMA application_id=1280657996; PRAGMA user_version=9"} {
		path := filepath.Join(t.TempDir(), "other.sqlite3")
		db, err := sql.Open("sqlite3", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if s, err := Open(path, map[string]int{"one": 10}); err == nil {
			s.Close()
			t.Fatal("unrelated or future database accepted")
		}
	}
}
