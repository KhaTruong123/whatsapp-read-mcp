package desktopdb

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"modernc.org/sqlite"
)

// States a sync run ends in. They are written to meta.source_state and
// returned in Result; they are codes, never text from the source.
const (
	StateOK               = "ok"
	StateSourceNotFound   = "source_not_found"
	StateNoFullDiskAccess = "no_full_disk_access"
	StateSourceBusy       = "source_busy"
	StateSchemaChanged    = "schema_changed"
	StateSourceUnreadable = "source_unreadable"
	StateAllowlistBad     = "allowlist_unreadable"
	StateStoreError       = "store_error"
	StateSyncRunning      = "sync_running"
)

// Errors a sync run returns for every state except ok.
var (
	ErrSourceNotFound   = errors.New("desktopdb: source not found")
	ErrNoFullDiskAccess = errors.New("desktopdb: no full disk access")
	ErrSourceBusy       = errors.New("desktopdb: source busy")
	ErrSchemaChanged    = errors.New("desktopdb: source schema changed")
	ErrSourceUnreadable = errors.New("desktopdb: source unreadable")
	ErrAllowlistBad     = errors.New("desktopdb: allowlist unreadable")
	ErrStore            = errors.New("desktopdb: store failed")
	ErrSyncRunning      = errors.New("desktopdb: another sync is running")
)

const busyMillis = 5000

// sourceDB is the WhatsApp Desktop database, opened read-only in place. No
// copy of it is ever written: a copy would hold every chat, allowlisted or not,
// in a folder any process of the same user can read.
type sourceDB struct {
	db *sql.DB
	// tx is one read transaction held for the whole run, so every query sees
	// the same snapshot and paging ends even while the app keeps writing.
	tx   *sql.Tx
	path string
	// unlocked is set when the file was opened without locks because it has no
	// write-ahead log; before records the main file at open time so a change
	// made while reading is detected.
	unlocked bool
	before   os.FileInfo
}

// openSource opens the live database without writing to any of its files.
//
//   - No -wal file: the app is closed or does not use a log. The file is opened
//     with immutable=1, so SQLite takes no lock and creates no -wal or -shm.
//   - -wal and -shm present: the app is running or was killed. The file is
//     opened with mode=ro and readonly_shm=1, so SQLite maps the existing -shm
//     read-only and never writes a read mark into it (plain mode=ro does).
//   - -wal without -shm: SQLite would have to create -shm next to the source,
//     so the run stops with ErrSourceBusy and keeps the old data.
func openSource(path string) (*sourceDB, error) {
	f, err := os.Open(path) // #nosec G304 -- the source path is fixed by the caller, never user input
	if err != nil {
		return nil, classifyOpen(err)
	}
	before, err := f.Stat()
	_ = f.Close()
	if err != nil {
		return nil, ErrSourceUnreadable
	}
	hasWal, err := exists(path + "-wal")
	if err != nil {
		return nil, classifyOpen(err)
	}
	hasShm, err := exists(path + "-shm")
	if err != nil {
		return nil, classifyOpen(err)
	}
	extra := url.Values{"_pragma": {"temp_store(2)"}}
	switch {
	case !hasWal:
		extra.Set("immutable", "1")
	case hasShm:
		extra.Set("readonly_shm", "1")
	default:
		return nil, ErrSourceBusy
	}
	db, err := store.OpenReadOnlyWith(path, busyMillis, extra)
	if err != nil {
		return nil, classifyOpenFailure(err)
	}
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		_ = db.Close()
		return nil, classifyQuery(err)
	}
	var n int
	if err := tx.QueryRowContext(context.Background(), `SELECT count(*) FROM sqlite_schema`).Scan(&n); err != nil {
		_ = tx.Rollback()
		_ = db.Close()
		return nil, classifyQuery(err)
	}
	return &sourceDB{db: db, tx: tx, path: path, unlocked: !hasWal, before: before}, nil
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// changed reports whether a file opened without locks was written while it
// was read; the next run reads it again. A locked read is consistent by itself.
func (s *sourceDB) changed() bool {
	if !s.unlocked {
		return false
	}
	if ok, err := exists(s.path + "-wal"); err != nil || ok {
		return true
	}
	now, err := os.Stat(s.path)
	return err != nil || now.Size() != s.before.Size() || !now.ModTime().Equal(s.before.ModTime()) || !os.SameFile(now, s.before)
}

func (s *sourceDB) close() {
	_ = s.tx.Rollback()
	_ = s.db.Close()
}

func classifyOpen(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ErrSourceNotFound
	case errors.Is(err, fs.ErrPermission):
		return ErrNoFullDiskAccess
	}
	return ErrSourceUnreadable
}

// classifyQuery maps a driver error to a state error. Driver text can carry
// SQL values, so it is dropped here.
func classifyQuery(err error) error {
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case 5, 6, 8, 15: // SQLITE_BUSY, SQLITE_LOCKED, SQLITE_READONLY (no usable read mark yet), SQLITE_PROTOCOL
			return ErrSourceBusy
		case 23: // SQLITE_AUTH
			return ErrNoFullDiskAccess
		}
	}
	if strings.Contains(strings.ToLower(err.Error()), "locked") {
		return ErrSourceBusy
	}
	return ErrSourceUnreadable
}

// classifyOpenFailure is classifyQuery for the moment the source is opened.
// The files were seen a moment earlier, so an open that cannot find or create
// one means the app is starting or stopping: a state to retry, not a broken source.
func classifyOpenFailure(err error) error {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == 14 { // SQLITE_CANTOPEN
		return ErrSourceBusy
	}
	return classifyQuery(err)
}

func stateOf(err error) string {
	switch {
	case errors.Is(err, ErrSourceNotFound):
		return StateSourceNotFound
	case errors.Is(err, ErrNoFullDiskAccess):
		return StateNoFullDiskAccess
	case errors.Is(err, ErrSourceBusy):
		return StateSourceBusy
	case errors.Is(err, ErrSchemaChanged):
		return StateSchemaChanged
	case errors.Is(err, ErrAllowlistBad):
		return StateAllowlistBad
	case errors.Is(err, ErrStore):
		return StateStoreError
	case errors.Is(err, ErrSyncRunning):
		return StateSyncRunning
	}
	return StateSourceUnreadable
}

// sourceChat is one chat session of the source.
type sourceChat struct {
	pk          int64
	jid, name   string
	lastMessage sql.NullFloat64
}

// chats lists every chat session with a JID and the time of its newest message.
func (s *sourceDB) chats() ([]sourceChat, error) {
	rows, err := s.tx.QueryContext(context.Background(),
		`SELECT c.Z_PK, COALESCE(c.ZCONTACTJID,''), COALESCE(c.ZPARTNERNAME,''),
		        (SELECT max(m.ZMESSAGEDATE) FROM ZWAMESSAGE m WHERE m.ZCHATSESSION = c.Z_PK)
		   FROM ZWACHATSESSION c WHERE COALESCE(c.ZCONTACTJID,'') <> '' ORDER BY c.Z_PK`)
	if err != nil {
		return nil, classifyQuery(err)
	}
	defer func() { _ = rows.Close() }()
	var out []sourceChat
	for rows.Next() {
		var c sourceChat
		if err := rows.Scan(&c.pk, &c.jid, &c.name, &c.lastMessage); err != nil {
			return nil, classifyQuery(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, classifyQuery(err)
	}
	return out, nil
}

// chatKind derives the kind from the JID suffix, which does not depend on the
// app's session type codes.
func chatKind(jid string) string {
	switch {
	case strings.HasSuffix(jid, "@g.us"):
		return "group"
	case strings.HasSuffix(jid, "@s.whatsapp.net"), strings.HasSuffix(jid, "@lid"):
		return "direct"
	}
	return "other"
}
