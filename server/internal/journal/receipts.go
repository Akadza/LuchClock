package journal

import (
	"database/sql"
	"errors"
)

// SequencedRecord is an opaque event with a producer-assigned sequence.
type SequencedRecord struct {
	Sequence uint64
	Record Record
}

// ErrSequenceGap indicates missing events. The entire transaction is rolled back.
var ErrSequenceGap = errors.New("event sequence gap")

// AppendSequenced atomically acknowledges durable events, even after their
// visible journal entries were trimmed. Only the eight most recently created
// epochs per known stream are retained. The caller owns stream identity.
func (s *Store) AppendSequenced(stream, epoch string, records []SequencedRecord) (uint64, error) {
	if len(stream) == 0 || len(stream) > 64 || len(epoch) == 0 || len(epoch) > 64 ||
		len(records) == 0 || len(records) > 8 {
		return 0, ErrInvalid
	}
	var previous uint64
	for _, r := range records {
		if r.Sequence == 0 || r.Sequence > 1<<63-1 || (previous != 0 && r.Sequence != previous+1) {
			return 0, ErrInvalid
		}
		previous = r.Sequence
	}
	var ack uint64
	err := s.transaction(func(tx *sql.Tx) error {
		if err := tx.QueryRow("SELECT sequence FROM receipt_cursors WHERE stream=? AND epoch=?", stream, epoch).Scan(&ack); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		old := ack
		for _, r := range records {
			if r.Sequence <= ack { continue }
			if r.Sequence != ack+1 { return ErrSequenceGap }
			if err := insert(tx, r.Record); err != nil { return err }
			ack = r.Sequence
		}
		if ack == old { return nil }
		if _, err := tx.Exec(`INSERT INTO receipt_cursors(stream,epoch,sequence) VALUES(?,?,?)
			ON CONFLICT(stream,epoch) DO UPDATE SET sequence=excluded.sequence`, stream, epoch, ack); err != nil { return err }
		_, err := tx.Exec(`DELETE FROM receipt_cursors WHERE stream=?1 AND id NOT IN
			(SELECT id FROM receipt_cursors WHERE stream=?1 ORDER BY id DESC LIMIT 8)`, stream)
		return err
	})
	if err != nil { return 0, err }
	return ack, nil
}

// Receipt reads the persisted high-water mark without a write transaction.
func (s *Store) Receipt(stream, epoch string) (uint64, error) {
	var ack uint64
	err := s.db.QueryRow("SELECT sequence FROM receipt_cursors WHERE stream=? AND epoch=?", stream, epoch).Scan(&ack)
	if errors.Is(err, sql.ErrNoRows) { return 0, nil }
	return ack, err
}
