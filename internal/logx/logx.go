// Package logx is the only logger. It has no way to log free text: events,
// count keys and error codes are typed constants, so a message body, a JID or
// a driver error string cannot reach a log line by accident.
package logx

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// MaxFileBytes is the size at which a log file is truncated.
const MaxFileBytes = 5 * 1024 * 1024

// EventName names what happened.
type EventName string

// CountKey names a numeric field.
type CountKey string

// ErrCode is a stable error identifier. Errors are logged as codes, never as err.Error().
type ErrCode string

// Binary names the program that owns a log file.
type Binary string

// Events.
const (
	EventStoreOpened    EventName = "store_opened"
	EventStoreWrite     EventName = "store_write"
	EventReadPage       EventName = "read_page"
	EventSearch         EventName = "search"
	EventChatSummaries  EventName = "chat_summaries"
	EventMediaInfo      EventName = "media_info"
	EventMediaEnqueue   EventName = "media_enqueue"
	EventGateScope      EventName = "gate_scope"
	EventGateRefused    EventName = "gate_refused"
	EventAllowlistError EventName = "allowlist_error"
	EventSyncStarted    EventName = "sync_started"
	EventSyncFinished   EventName = "sync_finished"
	EventSyncChat       EventName = "sync_chat"
	EventMediaCopy      EventName = "media_copy"
	EventSyncResources  EventName = "sync_resources"
)

// Count keys.
const (
	KeyRows    CountKey = "rows"
	KeyScopes  CountKey = "scopes"
	KeyLimit   CountKey = "limit"
	KeyPending CountKey = "pending"
	KeyElapsed CountKey = "elapsed"
	KeyChats   CountKey = "chats"
	KeyCopied  CountKey = "copied"
	KeyRevoked CountKey = "revoked"
	KeyDeleted CountKey = "deleted"
	// KeyPeakRSSKB is the peak resident memory of the process, in kilobytes.
	KeyPeakRSSKB CountKey = "peak_rss_kb"
)

// Error codes.
const (
	CodeOpenFailed          ErrCode = "open_failed"
	CodeQueryFailed         ErrCode = "query_failed"
	CodeWriteFailed         ErrCode = "write_failed"
	CodeChatNotAvailable    ErrCode = "chat_not_available"
	CodeAllowlistUnreadable ErrCode = "allowlist_unreadable"
	CodeMediaNotAvailable   ErrCode = "media_not_available"
	CodeQueueFull           ErrCode = "queue_full"
	CodeSourceNotFound      ErrCode = "source_not_found"
	CodeNoFullDiskAccess    ErrCode = "no_full_disk_access"
	CodeSourceBusy          ErrCode = "source_busy"
	CodeSyncRunning         ErrCode = "sync_running"
	CodeSchemaChanged       ErrCode = "schema_changed"
	CodeMediaUnavailable    ErrCode = "media_unavailable"
	CodeMediaTooLarge       ErrCode = "media_too_large"
	CodeMediaCopyFailed     ErrCode = "media_copy_failed"
	CodeMessageChanged      ErrCode = "message_changed"
	// CodeStoreRebuilt marks a damaged store file that was emptied on open.
	CodeStoreRebuilt ErrCode = "store_rebuilt"
)

// Binaries.
const (
	BinaryWaMcp         Binary = "wa-mcp"
	BinaryWaDesktopSync Binary = "wa-desktop-sync"
)

// Field is one typed value on an event.
type Field struct {
	key string
	val any
}

// Count is a numeric field.
func Count(key CountKey, n int) Field { return Field{key: string(key), val: n} }

// Dur is a duration field, logged in milliseconds under key+"_ms".
func Dur(key CountKey, d time.Duration) Field {
	return Field{key: string(key) + "_ms", val: d.Milliseconds()}
}

// Code is an error code field.
func Code(c ErrCode) Field { return Field{key: "code", val: string(c)} }

// Logger writes one JSON line per event. A nil *Logger discards everything.
type Logger struct {
	mu     sync.Mutex
	w      io.Writer
	closer io.Closer
}

// New logs to w (wa-mcp passes stderr).
func New(w io.Writer) *Logger { return &Logger{w: w} }

// OpenFile logs to logs/<binary>.log in the data directory, mode 0600,
// truncating the file when it reaches MaxFileBytes. It follows no link: a link
// or a hard linked file in place of the log folder or the log file is refused,
// and the file it pointed at is not touched.
func OpenFile(dir datadir.Dir, binary Binary) (*Logger, error) {
	root, err := dir.OpenRoot()
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	logs, err := root.OpenSubdir("logs", true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = logs.Close() }()
	f, err := logs.OpenFile(string(binary)+".log", os.O_WRONLY|os.O_APPEND|os.O_CREATE)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &Logger{w: &truncatingFile{f: f, size: info.Size()}, closer: f}, nil
}

// Event writes one line. Write failures are dropped: logging must never break a read.
func (l *Logger) Event(name EventName, fields ...Field) {
	if l == nil {
		return
	}
	line := map[string]any{"ts": time.Now().UTC().Format(time.RFC3339Nano), "event": string(name)}
	for _, f := range fields {
		line[f.key] = f.val
	}
	raw, err := json.Marshal(line)
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.w.Write(raw)
}

// Close closes the underlying file, if any.
func (l *Logger) Close() error {
	if l == nil || l.closer == nil {
		return nil
	}
	return l.closer.Close()
}

type truncatingFile struct {
	f    *os.File
	size int64
}

func (t *truncatingFile) Write(p []byte) (int, error) {
	if t.size+int64(len(p)) > MaxFileBytes {
		if err := t.f.Truncate(0); err != nil {
			return 0, err
		}
		t.size = 0
	}
	n, err := t.f.Write(p)
	t.size += int64(n)
	return n, err
}
