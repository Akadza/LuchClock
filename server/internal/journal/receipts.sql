-- Generic high-water marks: independent of journal entry retention.
CREATE TABLE receipt_cursors (
    id INTEGER PRIMARY KEY,
    stream TEXT NOT NULL,
    epoch TEXT NOT NULL,
    sequence INTEGER NOT NULL CHECK (sequence >= 1),
    UNIQUE(stream, epoch)
) STRICT;
PRAGMA user_version = 2;
