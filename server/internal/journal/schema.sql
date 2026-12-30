-- Journal membership and retention are independent of event semantics.
CREATE TABLE journals (
    name TEXT PRIMARY KEY NOT NULL,
    capacity INTEGER NOT NULL CHECK (capacity BETWEEN 1 AND 1000),
    revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
    config_version INTEGER NOT NULL DEFAULT 1 CHECK (config_version >= 1)
) STRICT;

CREATE TABLE events (
    id INTEGER PRIMARY KEY,
    at_us INTEGER NOT NULL,
    source TEXT NOT NULL,
    code TEXT NOT NULL,
    level TEXT NOT NULL,
    message TEXT NOT NULL
) STRICT;

CREATE TABLE journal_entries (
    journal TEXT NOT NULL REFERENCES journals(name),
    event_id INTEGER NOT NULL REFERENCES events(id),
    PRIMARY KEY (journal, event_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX entries_by_event ON journal_entries(event_id);
CREATE TRIGGER collect_orphan AFTER DELETE ON journal_entries
WHEN NOT EXISTS (SELECT 1 FROM journal_entries WHERE event_id = OLD.event_id)
BEGIN
    DELETE FROM events WHERE id = OLD.event_id;
END;
PRAGMA application_id = 1280657996;
PRAGMA user_version = 1;
