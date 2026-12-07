// Package store holds messages.db (written by the ingest side, read by wa-mcp)
// and media-queue.db (the only file wa-mcp opens read-write).
package store

import (
	"database/sql"
	"errors"
	"net/url"
	"strconv"

	// Pure Go SQLite driver: no cgo, so friends can compile without Command Line Tools.
	_ "modernc.org/sqlite"
)

// SchemaVersion is stored in meta.schema_version.
const SchemaVersion = 1

// Sentinel errors. Driver errors can carry JIDs or SQL values, so callers only
// ever see these.
var (
	ErrStoreOpen         = errors.New("store: open failed")
	ErrStoreQuery        = errors.New("store: query failed")
	ErrStoreWrite        = errors.New("store: write failed")
	ErrNotFound          = errors.New("store: not found")
	ErrMediaNotAvailable = errors.New("store: media not available")
	ErrQueueFull         = errors.New("store: media queue is full")
)

const messagesSchema = `
CREATE TABLE IF NOT EXISTS chats (
  jid TEXT PRIMARY KEY,
  name TEXT,
  kind TEXT CHECK(kind IN ('group','direct','other')),
  last_message_at INTEGER
);
CREATE TABLE IF NOT EXISTS messages (
  id INTEGER PRIMARY KEY,
  chat_jid TEXT NOT NULL,
  source_id TEXT NOT NULL,
  sender_jid TEXT,
  sender_name TEXT,
  from_me INTEGER NOT NULL,
  sent_at INTEGER NOT NULL,
  kind TEXT NOT NULL,
  text TEXT,
  file_name TEXT,
  has_media INTEGER NOT NULL,
  media_ref TEXT,
  edited INTEGER NOT NULL DEFAULT 0,
  revoked INTEGER NOT NULL DEFAULT 0,
  UNIQUE(chat_jid, source_id)
);
CREATE INDEX IF NOT EXISTS messages_chat_time ON messages(chat_jid, sent_at, id);
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT
);`

const queueSchema = `
CREATE TABLE IF NOT EXISTS requests (
  message_id INTEGER PRIMARY KEY,
  requested_at INTEGER,
  status TEXT CHECK(status IN ('queued','working','done','failed','unavailable')),
  file_rel TEXT,
  error_code TEXT,
  updated_at INTEGER,
  chat_jid TEXT,
  source_id TEXT
);`

// dsn builds a file: URI with the given pragmas applied to every pooled connection.
func dsn(path string, readOnly bool, extra url.Values, busyMillis int) string {
	q := url.Values{}
	for k, v := range extra {
		q[k] = v
	}
	q.Add("_pragma", "busy_timeout("+strconv.Itoa(busyMillis)+")")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	}
	u := url.URL{Path: path}
	return "file:" + u.EscapedPath() + "?" + q.Encode()
}

func openDB(dsnValue string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsnValue)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}
