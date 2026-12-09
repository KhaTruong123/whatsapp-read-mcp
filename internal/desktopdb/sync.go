package desktopdb

import (
	"strconv"
	"strings"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// afterSourceOpen is a test seam; it runs while the source is open.
var afterSourceOpen = func() {}

// rereadWindow is how far back every run re-reads, to pick up edits and deletions.
const rereadWindow = 7 * 24 * time.Hour

// Config says where a sync run reads and writes.
type Config struct {
	// SourcePath is the Desktop app's ChatStorage.sqlite.
	SourcePath string
	// Container is the app's group container. Media references are resolved
	// under its Message folder.
	Container string
	Dir       datadir.Dir
	Gate      *access.Gate
	Log       *logx.Logger
	// Now defaults to time.Now.
	Now func() time.Time
	// MaxMediaBytes caps one copied file; zero means 100 MB.
	MaxMediaBytes int64
}

// Result counts what a run did. It holds counts and codes only.
type Result struct {
	State        string
	Chats        int // allowlisted chats found in the source
	Messages     int // rows copied or refreshed
	Revoked      int
	Deleted      int // rows of chats no longer allowed
	MediaDone    int
	MediaFailed  int
	Missing      []string // required table and column names that are absent
	Degraded     []string
	SourceSchema string
}

// Run does one sync: purge what is no longer allowed, check the source,
// refresh the catalog rows of allowlisted chats, copy their messages, then serve the media queue.
// The returned error is one of the Err values, or nil with State "ok".
func Run(cfg Config) (Result, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	res := Result{}
	fail := func(w *store.Writer, err error) (Result, error) {
		res.State = stateOf(err)
		if w != nil {
			w.RollbackStage()
			_ = w.SetMeta("source_state", res.State)
			_ = w.SetMeta("last_run_at", strconv.FormatInt(cfg.Now().UnixMilli(), 10))
		}
		cfg.Log.Event(logx.EventSyncFinished, logx.Code(codeOf(res.State)))
		return res, err
	}
	if err := cfg.Dir.Ensure(); err != nil {
		return fail(nil, ErrStore)
	}
	// Every file operation in the data folder goes through this one handle, so
	// a link planted inside the folder can never lead a write somewhere else.
	root, err := cfg.Dir.OpenRoot()
	if err != nil {
		return fail(nil, ErrStore)
	}
	defer func() { _ = root.Close() }()
	unlock, err := lockRun(root)
	if err != nil {
		return fail(nil, err)
	}
	defer unlock()
	removeLeftoverSnapshots(root)
	w, err := store.OpenWriterIn(root, "messages.db", cfg.Log)
	if err != nil {
		return fail(nil, ErrStore)
	}
	defer func() { _ = w.Close() }()
	q, err := store.OpenQueueIn(root, "media-queue.db", cfg.Log)
	if err != nil {
		return fail(w, ErrStore)
	}
	defer func() { _ = q.Close() }()

	cfg.Log.Event(logx.EventSyncStarted)
	scopes, err := cfg.Gate.AllScopes()
	if err != nil {
		return fail(w, ErrAllowlistBad)
	}
	allowed := scopes.JIDs()

	// Removal takes effect even when the source cannot be read.
	deleted, err := purgeRemoved(root, w, q, allowed)
	if err != nil {
		return fail(w, ErrStore)
	}
	res.Deleted = deleted

	src, err := openSource(cfg.SourcePath)
	if err != nil {
		return fail(w, err)
	}
	defer src.close()
	afterSourceOpen()
	schema, err := readSchema(src.tx)
	if err != nil {
		return fail(w, classifyQuery(err))
	}
	res.SourceSchema, res.Degraded = schema.namesJSON(), schema.Degraded
	_ = w.SetMeta("source_schema", res.SourceSchema)
	_ = w.SetMeta("source_degraded", strings.Join(schema.Degraded, ","))
	if len(schema.Missing) > 0 {
		res.Missing = schema.Missing
		_ = w.SetMeta("source_missing", strings.Join(schema.Missing, ","))
		return fail(w, ErrSchemaChanged)
	}
	_ = w.SetMeta("source_missing", "")

	// A lock-free read can be torn by a write to the main file, so nothing it
	// produces is saved until the change check at the end has passed.
	if src.unlocked {
		if err := w.BeginStage(); err != nil {
			return fail(w, ErrStore)
		}
	}
	chats, err := src.chats()
	if err != nil {
		return fail(w, err)
	}
	allowedSet := map[string]bool{}
	for _, jid := range allowed {
		allowedSet[jid] = true
	}
	byJID := map[string]sourceChat{}
	for _, c := range chats {
		if !allowedSet[c.jid] {
			continue
		}
		kind := chatKind(c.jid)
		last := int64(0)
		if c.lastMessage.Valid {
			last = CoreDataToUnixMilli(c.lastMessage.Float64)
		}
		if err := w.UpsertChat(store.Chat{JID: c.jid, Name: c.name, Kind: kind, LastMessageAt: last}); err != nil {
			return fail(w, ErrStore)
		}
		byJID[c.jid] = c
	}
	res.Chats = len(byJID)

	query := messageSelect(schema)
	cutoffMs := cfg.Now().Add(-rereadWindow).UnixMilli()
	for _, jid := range allowed {
		c, ok := byJID[jid]
		if !ok {
			continue
		}
		copied, revoked, err := syncChat(src, w, query, c, cutoffMs)
		if err != nil {
			return fail(w, err)
		}
		res.Messages += copied
		res.Revoked += revoked
		cfg.Log.Event(logx.EventSyncChat, logx.Count(logx.KeyCopied, copied), logx.Count(logx.KeyRevoked, revoked))
	}
	if src.changed() {
		return fail(w, ErrSourceBusy)
	}
	if err := w.CommitStage(); err != nil {
		return fail(w, ErrStore)
	}

	done, failed, err := serveMedia(cfg, root, w, q, schemaRoot(cfg))
	res.MediaDone, res.MediaFailed = done, failed
	if err != nil {
		return fail(w, ErrStore)
	}

	res.State = StateOK
	_ = w.SetMeta("source_state", StateOK)
	_ = w.SetMeta("last_ingest_at", strconv.FormatInt(cfg.Now().UnixMilli(), 10))
	_ = w.SetMeta("last_run_at", strconv.FormatInt(cfg.Now().UnixMilli(), 10))
	cfg.Log.Event(logx.EventSyncFinished, logx.Count(logx.KeyChats, res.Chats), logx.Count(logx.KeyCopied, res.Messages),
		logx.Count(logx.KeyRevoked, res.Revoked), logx.Count(logx.KeyDeleted, res.Deleted))
	return res, nil
}

func codeOf(state string) logx.ErrCode {
	switch state {
	case StateSourceNotFound:
		return logx.CodeSourceNotFound
	case StateNoFullDiskAccess:
		return logx.CodeNoFullDiskAccess
	case StateSourceBusy:
		return logx.CodeSourceBusy
	case StateSchemaChanged:
		return logx.CodeSchemaChanged
	case StateAllowlistBad:
		return logx.CodeAllowlistUnreadable
	case StateStoreError:
		return logx.CodeWriteFailed
	case StateSyncRunning:
		return logx.CodeSyncRunning
	}
	return logx.CodeQueryFailed
}

// compactStore is a variable so a test can make the compaction fail.
var compactStore = (*store.Writer).Compact

// purgeRemoved deletes the rows, catalog entries, watermarks, queue requests
// and media files of every chat that is not on the allowlist. When a purge
// is not compacted yet it compacts messages.db, so deleted text and names do not stay in
// them.
func purgeRemoved(root *datadir.Root, w *store.Writer, q *store.Queue, allowed []string) (int, error) {
	if _, err := q.PurgeOutside(allowed); err != nil {
		return 0, err
	}
	deleted, err := w.DeleteChatsExcept(allowed)
	if err != nil {
		return 0, err
	}
	if _, err := w.DeleteCatalogExcept(allowed); err != nil {
		return 0, err
	}
	// Compact whenever an earlier purge is not compacted yet, not only after
	// this run deleted rows: a compaction that failed must be retried.
	pending, err := w.NeedsCompact()
	if err != nil {
		return 0, err
	}
	if pending {
		if err := compactStore(w); err != nil {
			return 0, err
		}
	}
	if err := q.ResetWorking(); err != nil {
		return 0, err
	}
	ids, err := w.MessageIDsIn(allowed)
	if err != nil {
		return 0, err
	}
	if err := sweepMedia(root, ids); err != nil {
		return 0, err
	}
	return deleted, nil
}

// syncChat copies the new and recent rows of one chat, then marks rows in the
// window that the source no longer has as revoked.
func syncChat(src *sourceDB, w *store.Writer, query string, c sourceChat, cutoffMs int64) (copied, revoked int, err error) {
	wmKey := "wm:" + c.jid
	wm := int64(0)
	if v, ok, merr := w.Meta(wmKey); merr != nil {
		return 0, 0, ErrStore
	} else if ok {
		wm, _ = strconv.ParseInt(v, 10, 64)
	}
	cutoff := UnixMilliToCoreData(cutoffMs)
	present := map[string]struct{}{}
	cursor, high := int64(0), wm
	for {
		recs, last, qerr := src.readPage(query, c.pk, cursor, wm, cutoff, c.jid)
		if qerr != nil {
			return copied, revoked, qerr
		}
		if len(recs) == 0 {
			break
		}
		if err := w.UpsertMessages(recs); err != nil {
			return copied, revoked, ErrStore
		}
		for _, r := range recs {
			if r.SentAt >= cutoffMs {
				present[r.SourceID] = struct{}{}
			}
		}
		copied += len(recs)
		cursor = last
		high = max(high, last)
		if err := w.SetMeta(wmKey, strconv.FormatInt(high, 10)); err != nil {
			return copied, revoked, ErrStore
		}
		if len(recs) < pageSize {
			break
		}
	}
	revoked, err = w.RevokeMissing(c.jid, cutoffMs, present)
	if err != nil {
		return copied, revoked, ErrStore
	}
	return copied, revoked, nil
}
