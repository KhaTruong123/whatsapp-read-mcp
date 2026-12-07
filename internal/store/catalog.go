package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sort"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

// ErrNoSearchWords is returned when a catalog search has no usable word.
var ErrNoSearchWords = errors.New("store: no search words")

// CatalogEntry is one chat as the admin CLI lists it. It carries no message text.
type CatalogEntry struct {
	JID           string
	Name          string
	Kind          string
	LastMessageAt int64
}

// ChatStat holds counts and times for one chat. It carries no message text.
type ChatStat struct {
	MessageCount int
	NewestAt     int64
}

// Catalog opens messages.db read-only for the admin CLI: it searches chat
// names before a chat is allowed, and reports counts for status. It is
// deliberately a separate type from Reader: Reader needs an allowlist scope,
// Catalog does not, so the MCP server must never use it (a test enforces that).
type Catalog struct {
	db   *sql.DB
	file *os.File
}

// OpenCatalog opens the file with mode=ro and query_only. Like OpenReader it
// refuses links and lets SQLite read the checked file through /dev/fd.
func OpenCatalog(path string, log *logx.Logger) (*Catalog, error) {
	f, err := openStoreFileReadOnly(path)
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	db, err := openOnDescriptor(f, true, nil)
	if err != nil {
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM sqlite_master WHERE name IN ('chats','messages','meta')`).Scan(&n); err != nil || n != 3 {
		_ = db.Close()
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	log.Event(logx.EventStoreOpened)
	return &Catalog{db: db, file: f}, nil
}

// Close closes the database and the file.
func (c *Catalog) Close() error {
	err := c.db.Close()
	_ = c.file.Close()
	return err
}

// Search returns chats whose name contains every word (case-insensitive),
// newest activity first, at most limit rows.
func (c *Catalog) Search(words string, limit int) ([]CatalogEntry, error) {
	terms := strings.Fields(strings.ToLower(words))
	if len(terms) == 0 {
		return nil, ErrNoSearchWords
	}
	rows, err := c.db.QueryContext(context.Background(),
		`SELECT jid, COALESCE(name,''), COALESCE(kind,'other'), COALESCE(last_message_at,0) FROM chats ORDER BY last_message_at DESC, jid`)
	if err != nil {
		return nil, ErrStoreQuery
	}
	defer func() { _ = rows.Close() }()
	var out []CatalogEntry
	for rows.Next() {
		var e CatalogEntry
		if err := rows.Scan(&e.JID, &e.Name, &e.Kind, &e.LastMessageAt); err != nil {
			return nil, ErrStoreQuery
		}
		lower := strings.ToLower(e.Name)
		match := true
		for _, t := range terms {
			if !strings.Contains(lower, t) {
				match = false
				break
			}
		}
		if match {
			out = append(out, e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, ErrStoreQuery
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastMessageAt > out[j].LastMessageAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Stats returns the message count and newest message time of each chat.
// A chat with no messages is present with zero values.
func (c *Catalog) Stats(jids []string) (map[string]ChatStat, error) {
	out := make(map[string]ChatStat, len(jids))
	for _, jid := range jids {
		var s ChatStat
		err := c.db.QueryRowContext(context.Background(),
			`SELECT count(*), COALESCE(max(sent_at),0) FROM messages WHERE chat_jid = ?`, jid).Scan(&s.MessageCount, &s.NewestAt)
		if err != nil {
			return nil, ErrStoreQuery
		}
		out[jid] = s
	}
	return out, nil
}

// Meta returns one meta value; ok is false when the key is absent.
func (c *Catalog) Meta(key string) (value string, ok bool, err error) {
	err = c.db.QueryRowContext(context.Background(), `SELECT COALESCE(value,'') FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, ErrStoreQuery
	}
	return value, true, nil
}
