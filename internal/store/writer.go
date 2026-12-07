package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

const batchSize = 500

// runMarkerSuffix is added to the store name to get the run marker name.
const runMarkerSuffix = ".running"

// Chat is one row of the chat catalog.
type Chat struct {
	JID           string
	Name          string
	Kind          string // group, direct or other
	LastMessageAt int64  // Unix milliseconds UTC
}

// Record is one message as the ingest side writes it.
type Record struct {
	ChatJID    string
	SourceID   string
	SenderJID  string
	SenderName string
	FromMe     bool
	SentAt     int64 // Unix milliseconds UTC
	Kind       string
	Text       string
	FileName   string
	HasMedia   bool
	MediaRef   string // route-specific JSON; readers never select it
	Edited     bool
	Revoked    bool
}

// Writer owns messages.db for the ingest side.
type Writer struct {
	path string
	// file is the checked messages.db that SQLite reads through /dev/fd.
	file *os.File
	db   *sql.DB
	log  *logx.Logger
	// root and marker name the run marker, removed after a clean close.
	root   *datadir.Root
	marker string
	// stage, when set, is one open transaction that every write joins until
	// CommitStage or RollbackStage.
	stage *sql.Tx
}

// execer is what both a database and a transaction offer.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// q is the staged transaction while one is open, else the database.
func (w *Writer) q() execer {
	if w.stage != nil {
		return w.stage
	}
	return w.db
}

// BeginStage starts one transaction that holds every write until CommitStage.
// Until then no other reader sees the writes and RollbackStage drops them.
func (w *Writer) BeginStage() error {
	if w.stage != nil {
		return w.failed()
	}
	tx, err := w.db.Begin()
	if err != nil {
		return w.failed()
	}
	w.stage = tx
	return nil
}

// CommitStage saves everything written since BeginStage.
func (w *Writer) CommitStage() error {
	tx := w.stage
	if tx == nil {
		return nil
	}
	w.stage = nil
	if err := tx.Commit(); err != nil {
		return w.failed()
	}
	return nil
}

// RollbackStage drops everything written since BeginStage. It does nothing
// when no stage is open.
func (w *Writer) RollbackStage() {
	if w.stage == nil {
		return
	}
	_ = w.stage.Rollback()
	w.stage = nil
}

// OpenWriter creates messages.db (mode 0600) if needed and applies the schema.
// The file and its -journal, -wal and -shm siblings must not be links. SQLite
// opens the checked file, never the path, so the journal is kept in memory
// (see openStoreDB); a damaged file is emptied and the next sync refills it.
func OpenWriter(path string, log *logx.Logger) (*Writer, error) {
	root, err := datadir.OpenRootAt(filepath.Dir(path))
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	defer func() { _ = root.Close() }()
	return OpenWriterIn(root, filepath.Base(path), log)
}

// OpenWriterIn is OpenWriter for a file inside an opened data folder.
func OpenWriterIn(root *datadir.Root, name string, log *logx.Logger) (*Writer, error) {
	marker := name + runMarkerSuffix
	db, f, err := openStoreDB(root, name, marker, nil, log)
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	own, err := root.Clone()
	fail := func() (*Writer, error) {
		_ = db.Close()
		_ = f.Close()
		if own != nil {
			_ = own.Raw().Remove(marker)
			_ = own.Close()
		}
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	if err != nil {
		_ = root.Raw().Remove(marker)
		return fail()
	}
	if _, err := db.Exec(messagesSchema); err != nil {
		return fail()
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO meta(key, value) VALUES ('schema_version', ?)`, strconv.Itoa(SchemaVersion)); err != nil {
		return fail()
	}
	log.Event(logx.EventStoreOpened)
	return &Writer{path: root.Join(name), file: f, db: db, log: log, root: own, marker: marker}, nil
}

// OpenReader opens a read-only reader on the file this writer holds, so it
// reads the checked file even when the name in the folder was replaced.
func (w *Writer) OpenReader() (*Reader, error) {
	f, err := dupFile(w.file)
	if err != nil {
		w.log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	return openReaderOn(f, w.log)
}

// Close closes the database and the file.
//
// The run marker is removed only after the database closed without error, so
// a run that fails to close cleanly makes the next open rebuild the file.
func (w *Writer) Close() error {
	w.RollbackStage()
	err := w.db.Close()
	_ = w.file.Close()
	if err == nil {
		err = w.root.Raw().Remove(w.marker)
	}
	_ = w.root.Close()
	return err
}

func (w *Writer) failed() error {
	w.log.Event(logx.EventStoreWrite, logx.Code(logx.CodeWriteFailed))
	return ErrStoreWrite
}

// UpsertChat inserts or updates one catalog row.
func (w *Writer) UpsertChat(c Chat) error {
	_, err := w.q().Exec(`INSERT INTO chats(jid, name, kind, last_message_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET name=excluded.name, kind=excluded.kind, last_message_at=excluded.last_message_at`,
		c.JID, c.Name, c.Kind, c.LastMessageAt)
	if err != nil {
		return w.failed()
	}
	return nil
}

// UpsertMessages writes records keyed on (chat_jid, source_id), in
// transactions of up to 500 rows. A row that already exists keeps its id.
func (w *Writer) UpsertMessages(recs []Record) error {
	for start := 0; start < len(recs); start += batchSize {
		end := min(start+batchSize, len(recs))
		if err := w.upsertBatch(recs[start:end]); err != nil {
			return err
		}
	}
	w.log.Event(logx.EventStoreWrite, logx.Count(logx.KeyRows, len(recs)))
	return nil
}

func (w *Writer) upsertBatch(recs []Record) error {
	tx, own := w.stage, false
	if tx == nil {
		var err error
		if tx, err = w.db.Begin(); err != nil {
			return w.failed()
		}
		own = true
	}
	stmt, err := tx.Prepare(`INSERT INTO messages
		(chat_jid, source_id, sender_jid, sender_name, from_me, sent_at, kind, text, file_name, has_media, media_ref, edited, revoked)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chat_jid, source_id) DO UPDATE SET
		  sender_jid=excluded.sender_jid, sender_name=excluded.sender_name, from_me=excluded.from_me,
		  sent_at=excluded.sent_at, kind=excluded.kind, text=excluded.text, file_name=excluded.file_name,
		  has_media=excluded.has_media, media_ref=excluded.media_ref, edited=excluded.edited, revoked=excluded.revoked`)
	if err != nil {
		if own {
			_ = tx.Rollback()
		}
		return w.failed()
	}
	defer func() { _ = stmt.Close() }()
	for _, r := range recs {
		_, err := stmt.Exec(r.ChatJID, r.SourceID, r.SenderJID, r.SenderName, b2i(r.FromMe), r.SentAt, r.Kind,
			r.Text, r.FileName, b2i(r.HasMedia), r.MediaRef, b2i(r.Edited), b2i(r.Revoked))
		if err != nil {
			if own {
				_ = tx.Rollback()
			}
			return w.failed()
		}
	}
	if own {
		if err := tx.Commit(); err != nil {
			return w.failed()
		}
	}
	return nil
}

// SetMeta stores one meta value (last_ingest_at, source_state, ...).
func (w *Writer) SetMeta(key, value string) error {
	_, err := w.q().Exec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	if err != nil {
		return w.failed()
	}
	return nil
}

// MessageID returns the row id of a message, or ErrNotFound.
func (w *Writer) MessageID(chatJID, sourceID string) (int64, error) {
	var id int64
	err := w.q().QueryRow(`SELECT id FROM messages WHERE chat_jid = ? AND source_id = ?`, chatJID, sourceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		w.log.Event(logx.EventStoreWrite, logx.Code(logx.CodeQueryFailed))
		return 0, ErrStoreQuery
	}
	return id, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
