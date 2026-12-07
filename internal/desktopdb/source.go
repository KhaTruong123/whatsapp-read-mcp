package desktopdb

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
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

// sourceDB is the WhatsApp Desktop database, opened read-only.
type sourceDB struct {
	db *sql.DB
}

// openSource checks the file can be reached and opens it with mode=ro and
// query_only. The permission probe reads no bytes; it only reports whether
// macOS lets this process open the file.
func openSource(path string) (*sourceDB, error) {
	f, err := os.Open(path) // #nosec G304 -- the source path is fixed by the caller, never user input
	if err != nil {
		return nil, classifyOpen(err)
	}
	_ = f.Close()
	db, err := store.OpenReadOnly(path, busyMillis)
	if err != nil {
		return nil, classifyQuery(err)
	}
	db.SetMaxOpenConns(1)
	return &sourceDB{db: db}, nil
}

func (s *sourceDB) close() { _ = s.db.Close() }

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
