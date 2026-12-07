package desktopdb

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
)

const busyMillis = 5000

// sourceDB is a private snapshot of the WhatsApp Desktop database, opened
// read-only. The live files in the app's container are only ever read.
type sourceDB struct {
	db  *sql.DB
	dir string
}

const snapshotPrefix = "snapshot-"

// openSource copies the database and its write-ahead log files into a private
// folder under parent, opens the copy and checks it. A torn copy fails the
// check and is retried once. The copy is removed by close, and here on error.
func openSource(path, parent string) (*sourceDB, error) {
	f, err := os.Open(path) // #nosec G304 -- the source path is fixed by the caller, never user input
	if err != nil {
		return nil, classifyOpen(err)
	}
	_ = f.Close()
	removeStaleSnapshots(parent)

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		s, err := snapshotOnce(path, parent)
		if err == nil {
			return s, nil
		}
		lastErr = err
		if errors.Is(err, ErrNoFullDiskAccess) || errors.Is(err, ErrSourceNotFound) {
			break
		}
	}
	return nil, lastErr
}

func snapshotOnce(path, parent string) (*sourceDB, error) {
	dir, err := os.MkdirTemp(parent, snapshotPrefix)
	if err != nil {
		return nil, ErrSourceUnreadable
	}
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // 0700 is the private folder mode
		_ = os.RemoveAll(dir)
		return nil, ErrSourceUnreadable
	}
	dst := filepath.Join(dir, "ChatStorage.sqlite")
	for i, suffix := range []string{"", "-wal", "-shm"} {
		if err := copyPlain(path+suffix, dst+suffix); err != nil {
			if i > 0 && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			_ = os.RemoveAll(dir)
			return nil, classifyOpen(err)
		}
	}
	db, err := store.OpenReadOnly(dst, busyMillis)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, classifyQuery(err)
	}
	db.SetMaxOpenConns(1)
	var verdict string
	if err := db.QueryRowContext(context.Background(), `PRAGMA quick_check`).Scan(&verdict); err != nil {
		_ = db.Close()
		_ = os.RemoveAll(dir)
		return nil, classifyQuery(err)
	}
	if verdict != "ok" {
		_ = db.Close()
		_ = os.RemoveAll(dir)
		return nil, ErrSourceUnreadable
	}
	return &sourceDB{db: db, dir: dir}, nil
}

// copyPlain copies src to a new private file with plain read-only access to src.
func copyPlain(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- fixed source path plus a fixed suffix
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- inside the private snapshot folder
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// removeStaleSnapshots deletes copies a crashed run left behind.
func removeStaleSnapshots(parent string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), snapshotPrefix) {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

func (s *sourceDB) close() {
	_ = s.db.Close()
	_ = os.RemoveAll(s.dir)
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
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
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
	rows, err := s.db.QueryContext(context.Background(),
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
