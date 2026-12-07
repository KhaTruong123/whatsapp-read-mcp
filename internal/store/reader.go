package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"modernc.org/sqlite"
)

const (
	// DefaultLimit applies when a caller passes a limit of zero or less.
	DefaultLimit = 50
	// MaxLimit caps one page.
	MaxLimit = 200
)

// Cursor marks a position for keyset paging. The zero value means "from the newest row".
type Cursor struct {
	SentAt int64
	ID     int64
}

// Message is a stored message as readers see it. media_ref is never selected.
type Message struct {
	ID         int64
	ChatJID    string
	SourceID   string
	SenderJID  string
	SenderName string
	FromMe     bool
	SentAt     int64
	Kind       string
	Text       string
	FileName   string
	HasMedia   bool
	Edited     bool
	Revoked    bool
}

// ChatSummary is one catalog row.
type ChatSummary struct {
	JID           string
	Name          string
	Kind          string
	LastMessageAt int64
	MessageCount  int
}

// MediaInfo describes the attachment of one message.
type MediaInfo struct {
	MessageID int64
	ChatJID   string
	SourceID  string
	Kind      string
	FileName  string
	HasMedia  bool
}

// Reader opens messages.db read-only. Every query method needs a scope that
// only access.Gate can build.
//
// The reader keeps one pinned connection. Its ATTACH limit is set to zero, so
// no statement can open a second database file, and the mutex serializes queries.
type Reader struct {
	// file is the checked messages.db that SQLite reads through /dev/fd.
	file *os.File
	db   *sql.DB
	conn *sql.Conn
	mu   sync.Mutex
	log  *logx.Logger
}

// sqliteLimitAttached is SQLITE_LIMIT_ATTACHED: how many databases may be attached.
const sqliteLimitAttached = 7

// OpenReader opens the file with mode=ro and query_only on every pooled
// connection. The file and its siblings must not be links, and SQLite reads
// the checked file through /dev/fd, never the path.
func OpenReader(path string, log *logx.Logger) (*Reader, error) {
	f, err := openStoreFileReadOnly(path)
	if err != nil {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	return openReaderOn(f, log)
}

// openReaderOn opens a reader on a checked file it then owns.
func openReaderOn(f *os.File, log *logx.Logger) (*Reader, error) {
	db, err := openOnDescriptor(f, true, nil)
	if err != nil {
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	if _, err := sqlite.Limit(conn, sqliteLimitAttached, 0); err != nil {
		_ = conn.Close()
		_ = db.Close()
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	// A missing or foreign file only fails on first use; check the schema now.
	var n int
	if err := conn.QueryRowContext(context.Background(), `SELECT count(*) FROM sqlite_master WHERE name IN ('chats','messages','meta')`).Scan(&n); err != nil || n != 3 {
		_ = conn.Close()
		_ = db.Close()
		_ = f.Close()
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeOpenFailed))
		return nil, ErrStoreOpen
	}
	log.Event(logx.EventStoreOpened)
	return &Reader{file: f, db: db, conn: conn, log: log}, nil
}

// Close closes the database.
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.conn.Close()
	err := r.db.Close()
	_ = r.file.Close()
	return err
}

func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return DefaultLimit
	case limit > MaxLimit:
		return MaxLimit
	}
	return limit
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func jidArgs(jids []string) []any {
	args := make([]any, len(jids))
	for i, j := range jids {
		args[i] = j
	}
	return args
}

func (r *Reader) queryFailed(ev logx.EventName) error {
	r.log.Event(ev, logx.Code(logx.CodeQueryFailed))
	return ErrStoreQuery
}

const messageColumns = `id, chat_jid, source_id, COALESCE(sender_jid,''), COALESCE(sender_name,''), from_me, sent_at, kind,
	COALESCE(text,''), COALESCE(file_name,''), has_media, edited, revoked`

func scanMessages(rows *sql.Rows) ([]Message, error) {
	var out []Message
	for rows.Next() {
		var m Message
		var fromMe, hasMedia, edited, revoked int
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SourceID, &m.SenderJID, &m.SenderName, &fromMe, &m.SentAt, &m.Kind,
			&m.Text, &m.FileName, &hasMedia, &edited, &revoked); err != nil {
			return nil, err
		}
		m.FromMe, m.HasMedia, m.Edited, m.Revoked = fromMe == 1, hasMedia == 1, edited == 1, revoked == 1
		out = append(out, m)
	}
	return out, rows.Err()
}

// cursorClause returns the SQL and args that keep rows strictly before the cursor.
func cursorClause(before Cursor) (string, []any) {
	if before == (Cursor{}) {
		return "", nil
	}
	return ` AND (sent_at < ? OR (sent_at = ? AND id < ?))`, []any{before.SentAt, before.SentAt, before.ID}
}

// ChatSummaries lists the catalog rows of the scoped chats, newest activity first.
func (r *Reader) ChatSummaries(scopes access.ScopeSet) ([]ChatSummary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	jids := scopes.JIDs()
	if len(jids) == 0 {
		return nil, nil
	}
	start := time.Now()
	query := "SELECT jid, COALESCE(name,''), COALESCE(kind,'other'), COALESCE(last_message_at,0)," + //nolint:gosec // only constant text and "?" placeholders are joined; values are bound
		" (SELECT count(*) FROM messages m WHERE m.chat_jid = chats.jid)" +
		" FROM chats WHERE jid IN (" + placeholders(len(jids)) + ") ORDER BY last_message_at DESC, jid"
	rows, err := r.conn.QueryContext(context.Background(), query, jidArgs(jids)...)
	if err != nil {
		return nil, r.queryFailed(logx.EventChatSummaries)
	}
	defer func() { _ = rows.Close() }()
	var out []ChatSummary
	for rows.Next() {
		var c ChatSummary
		if err := rows.Scan(&c.JID, &c.Name, &c.Kind, &c.LastMessageAt, &c.MessageCount); err != nil {
			return nil, r.queryFailed(logx.EventChatSummaries)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, r.queryFailed(logx.EventChatSummaries)
	}
	r.log.Event(logx.EventChatSummaries, logx.Count(logx.KeyRows, len(out)), logx.Dur(logx.KeyElapsed, time.Since(start)))
	return out, nil
}

// ReadPage returns the newest limit rows of one chat before the cursor, oldest first.
func (r *Reader) ReadPage(scope access.ChatScope, before Cursor, limit int) ([]Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	limit = clampLimit(limit)
	start := time.Now()
	clause, cargs := cursorClause(before)
	args := append([]any{scope.JID()}, cargs...)
	args = append(args, limit)
	query := "SELECT " + messageColumns + " FROM messages WHERE chat_jid = ?" + clause + //nolint:gosec // only constant text and "?" placeholders are joined; values are bound
		" ORDER BY sent_at DESC, id DESC LIMIT ?"
	rows, err := r.conn.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, r.queryFailed(logx.EventReadPage)
	}
	defer func() { _ = rows.Close() }()
	msgs, err := scanMessages(rows)
	if err != nil {
		return nil, r.queryFailed(logx.EventReadPage)
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	r.log.Event(logx.EventReadPage, logx.Count(logx.KeyRows, len(msgs)), logx.Dur(logx.KeyElapsed, time.Since(start)))
	return msgs, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Search finds messages whose text contains query, across the scoped chats, newest first.
func (r *Reader) Search(scopes access.ScopeSet, query string, before Cursor, limit int) ([]Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	jids := scopes.JIDs()
	if len(jids) == 0 || query == "" {
		return nil, nil
	}
	limit = clampLimit(limit)
	start := time.Now()
	clause, cargs := cursorClause(before)
	args := append(jidArgs(jids), `%`+likeEscaper.Replace(query)+`%`)
	args = append(args, cargs...)
	args = append(args, limit)
	stmt := "SELECT " + messageColumns + " FROM messages" + //nolint:gosec // only constant text and "?" placeholders are joined; values are bound
		" WHERE chat_jid IN (" + placeholders(len(jids)) + `) AND revoked = 0 AND text LIKE ? ESCAPE '\'` + clause +
		" ORDER BY sent_at DESC, id DESC LIMIT ?"
	rows, err := r.conn.QueryContext(context.Background(), stmt, args...)
	if err != nil {
		return nil, r.queryFailed(logx.EventSearch)
	}
	defer func() { _ = rows.Close() }()
	msgs, err := scanMessages(rows)
	if err != nil {
		return nil, r.queryFailed(logx.EventSearch)
	}
	r.log.Event(logx.EventSearch, logx.Count(logx.KeyRows, len(msgs)), logx.Count(logx.KeyScopes, len(jids)), logx.Dur(logx.KeyElapsed, time.Since(start)))
	return msgs, nil
}

// MediaInfo describes the attachment of a message inside the scoped chats.
// A missing id and an id in a hidden chat both return ErrMediaNotAvailable.
func (r *Reader) MediaInfo(scopes access.ScopeSet, messageID int64) (MediaInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	jids := scopes.JIDs()
	if len(jids) == 0 {
		r.log.Event(logx.EventMediaInfo, logx.Code(logx.CodeMediaNotAvailable))
		return MediaInfo{}, ErrMediaNotAvailable
	}
	args := append([]any{messageID}, jidArgs(jids)...)
	var m MediaInfo
	var hasMedia int
	err := r.conn.QueryRowContext(context.Background(), `SELECT id, chat_jid, source_id, kind, COALESCE(file_name,''), has_media FROM messages
		WHERE id = ? AND chat_jid IN (`+placeholders(len(jids))+`)`, args...).Scan(&m.MessageID, &m.ChatJID, &m.SourceID, &m.Kind, &m.FileName, &hasMedia)
	if errors.Is(err, sql.ErrNoRows) {
		r.log.Event(logx.EventMediaInfo, logx.Code(logx.CodeMediaNotAvailable))
		return MediaInfo{}, ErrMediaNotAvailable
	}
	if err != nil {
		return MediaInfo{}, r.queryFailed(logx.EventMediaInfo)
	}
	m.HasMedia = hasMedia == 1
	return m, nil
}
