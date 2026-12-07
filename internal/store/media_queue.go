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
	db, err := openDB(dsn(path, false, url.Values{"_txlock": {"immediate"}, "_pragma": {"journal_mode(DELETE)"}}, 5000))
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(queueSchema); err != nil {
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

// Enqueue asks for a media download. It is idempotent: a request that is
// already queued, working, done or unavailable is left alone, and a failed one
// is queued again. It returns ErrQueueFull when MaxPendingMedia requests are
// already queued or working.
func (q *Queue) Enqueue(messageID int64) error {
	tx, err := q.db.Begin()
	if err != nil {
		return q.failed()
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRow(`SELECT status FROM requests WHERE message_id = ?`, messageID).Scan(&status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return q.failed()
	}
	if err == nil && Status(status) != StatusFailed {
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
	_, err = tx.Exec(`INSERT INTO requests(message_id, requested_at, status, updated_at) VALUES (?, ?, 'queued', ?)
		ON CONFLICT(message_id) DO UPDATE SET status='queued', requested_at=excluded.requested_at,
		  updated_at=excluded.updated_at, error_code=NULL`, messageID, now, now)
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

// Result returns the state of one request and the file path it produced,
// relative to the media folder. ok is false when it was never enqueued.
func (q *Queue) Result(messageID int64) (st Status, fileRel string, ok bool, err error) {
	var s string
	var rel sql.NullString
	err = q.db.QueryRow(`SELECT status, file_rel FROM requests WHERE message_id = ?`, messageID).Scan(&s, &rel)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		q.log.Event(logx.EventMediaEnqueue, logx.Code(logx.CodeQueryFailed))
		return "", "", false, ErrStoreQuery
	}
	return Status(s), rel.String, true, nil
}
