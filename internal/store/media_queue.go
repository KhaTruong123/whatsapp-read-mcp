package store

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

// MaxPendingMedia is the most requests that may be queued or working at once.
const MaxPendingMedia = 20

// Status is the state of a media request.
type Status string

// Request states.
const (
	StatusQueued      Status = "queued"
	StatusWorking     Status = "working"
	StatusDone        Status = "done"
	StatusFailed      Status = "failed"
	StatusUnavailable Status = "unavailable"
)

// Queue is media-queue.db, the one file wa-mcp opens read-write.
type Queue struct {
	db  *sql.DB
	log *logx.Logger
}

// OpenQueue creates media-queue.db (mode 0600) if needed and applies the schema.
func OpenQueue(path string, log *logx.Logger) (*Queue, error) {
	f, err := datadir.CreateFile(path, os.O_RDWR|os.O_CREATE)
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	_ = f.Close()
	if err := backupLegacyQueue(path); err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	db, err := openDB(dsn(path, false, url.Values{"_txlock": {"immediate"}, "_pragma": {"journal_mode(DELETE)"}}, 5000))
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	db.SetMaxOpenConns(1)
	if err := migrateQueue(db); err != nil {
		_ = db.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	return &Queue{db: db, log: log}, nil
}

// Close closes the database.
func (q *Queue) Close() error { return q.db.Close() }

func (q *Queue) failed() error {
	q.log.Event(logx.EventMediaEnqueue, logx.Code(logx.CodeWriteFailed))
	return ErrStoreWrite
}

// Enqueue asks for a media download of one message, identified by its row id
// and by the chat and source id it had when it was requested. It is idempotent:
// a request for the same message that is already queued, working, done or
// unavailable is left alone, and a failed one is queued again. A row left by a
// different message that once had this id is replaced, and its file is ignored.
// It returns ErrQueueFull when MaxPendingMedia requests are already queued or
// working.
func (q *Queue) Enqueue(messageID int64, chatJID, sourceID string) error {
	tx, err := q.db.Begin()
	if err != nil {
		return q.failed()
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var oldChat, oldSource sql.NullString
	err = tx.QueryRow(`SELECT status, chat_jid, source_id FROM requests WHERE message_id = ?`, messageID).Scan(&status, &oldChat, &oldSource)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return q.failed()
	}
	sameMessage := err == nil && oldChat.Valid && oldSource.Valid && oldChat.String == chatJID && oldSource.String == sourceID
	if sameMessage && Status(status) != StatusFailed {
		return nil
	}

	var pending int
	if err := tx.QueryRow(`SELECT count(*) FROM requests WHERE status IN ('queued','working')`).Scan(&pending); err != nil {
		return q.failed()
	}
	if pending >= MaxPendingMedia {
		q.log.Event(logx.EventMediaEnqueue, logx.Count(logx.KeyPending, pending), logx.Code(logx.CodeQueueFull))
		return ErrQueueFull
	}
	now := time.Now().UnixMilli()
	_, err = tx.Exec(`INSERT INTO requests(message_id, requested_at, status, updated_at, chat_jid, source_id) VALUES (?, ?, 'queued', ?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET status='queued', requested_at=excluded.requested_at,
		  updated_at=excluded.updated_at, error_code=NULL, file_rel=NULL,
		  chat_jid=excluded.chat_jid, source_id=excluded.source_id`, messageID, now, now, chatJID, sourceID)
	if err != nil {
		return q.failed()
	}
	if err := tx.Commit(); err != nil {
		return q.failed()
	}
	q.log.Event(logx.EventMediaEnqueue, logx.Count(logx.KeyPending, pending+1))
	return nil
}

// Status returns the state of one request. ok is false when it was never enqueued.
func (q *Queue) Status(messageID int64) (st Status, ok bool, err error) {
	var s string
	err = q.db.QueryRow(`SELECT status FROM requests WHERE message_id = ?`, messageID).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		q.log.Event(logx.EventMediaEnqueue, logx.Code(logx.CodeQueryFailed))
		return "", false, ErrStoreQuery
	}
	return Status(s), true, nil
}

// PendingCount returns how many requests are queued or working.
func (q *Queue) PendingCount() (int, error) {
	var n int
	if err := q.db.QueryRow(`SELECT count(*) FROM requests WHERE status IN ('queued','working')`).Scan(&n); err != nil {
		q.log.Event(logx.EventMediaEnqueue, logx.Code(logx.CodeQueryFailed))
		return 0, ErrStoreQuery
	}
	return n, nil
}

// Request is one row of the queue.
type Request struct {
	Status Status
	// FileRel is the produced file, relative to the media folder.
	FileRel string
	// ChatJID and SourceID name the message the request was made for. Both are
	// empty on a row written before they were recorded.
	ChatJID  string
	SourceID string
}

// Matches reports whether the request was made for this message. A row with no
// recorded identity never matches.
func (r Request) Matches(chatJID, sourceID string) bool {
	return r.ChatJID != "" && r.SourceID != "" && r.ChatJID == chatJID && r.SourceID == sourceID
}

// Result returns one request. ok is false when it was never enqueued.
func (q *Queue) Result(messageID int64) (req Request, ok bool, err error) {
	var s string
	var rel, chat, src sql.NullString
	err = q.db.QueryRow(`SELECT status, file_rel, chat_jid, source_id FROM requests WHERE message_id = ?`, messageID).Scan(&s, &rel, &chat, &src)
	if errors.Is(err, sql.ErrNoRows) {
		return Request{}, false, nil
	}
	if err != nil {
		q.log.Event(logx.EventMediaEnqueue, logx.Code(logx.CodeQueryFailed))
		return Request{}, false, ErrStoreQuery
	}
	return Request{Status: Status(s), FileRel: rel.String, ChatJID: chat.String, SourceID: src.String}, true, nil
}

// backupLegacyQueue copies a queue file written before requests carried a
// message identity, so the upgrade can be undone. It does nothing for a new,
// empty or already upgraded file.
func backupLegacyQueue(path string) error {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return err
	}
	db, err := openDB(dsn(path, true, nil, 5000))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var tables, identity int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='requests'`).Scan(&tables); err != nil || tables == 0 {
		return err
	}
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('requests') WHERE name='source_id'`).Scan(&identity); err != nil || identity > 0 {
		return err
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is the queue file this process opens
	if err != nil {
		return err
	}
	f, err := datadir.CreateFile(path+".pre-identity.bak", os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// migrateQueue creates the schema and adds the message identity columns to a
// queue written without them. Old rows keep their data but carry no identity,
// so they never match a message and are requested again.
func migrateQueue(db *sql.DB) error {
	if _, err := db.Exec(queueSchema); err != nil {
		return err
	}
	for _, col := range []string{"chat_jid", "source_id"} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('requests') WHERE name = ?`, col).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE requests ADD COLUMN ` + col + ` TEXT`); err != nil {
				return err
			}
		}
	}
	return nil
}
