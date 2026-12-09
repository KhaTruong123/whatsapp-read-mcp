package store

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

// Claimed is a queue request a worker has taken. It carries the identity the
// request was made for, and Finish only succeeds while the row still has it.
type Claimed struct {
	MessageID int64
	ChatJID   string
	SourceID  string
}

// Claim takes the oldest queued request and marks it working. ok is false
// when nothing is queued. Rows written before requests carried a message
// identity are left alone: they cannot be finished safely.
func (q *Queue) Claim() (c Claimed, ok bool, err error) {
	tx, err := q.db.Begin()
	if err != nil {
		return Claimed{}, false, q.failed()
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRow(`SELECT message_id, chat_jid, source_id FROM requests
		WHERE status = 'queued' AND chat_jid IS NOT NULL AND source_id IS NOT NULL
		ORDER BY requested_at, message_id LIMIT 1`).Scan(&c.MessageID, &c.ChatJID, &c.SourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return Claimed{}, false, nil
	}
	if err != nil {
		return Claimed{}, false, q.failed()
	}
	if _, err := tx.Exec(`UPDATE requests SET status='working', updated_at=? WHERE message_id=?`, time.Now().UnixMilli(), c.MessageID); err != nil {
		return Claimed{}, false, q.failed()
	}
	if err := tx.Commit(); err != nil {
		return Claimed{}, false, q.failed()
	}
	return c, true, nil
}

// Finish records the outcome of a claimed request. It changes the row only
// while the row is still working and still names the claimed message, so a
// worker that was slow cannot write its result onto a request that replaced
// its own. It reports whether the row was changed.
func (q *Queue) Finish(c Claimed, st Status, fileRel, errCode string) (bool, error) {
	switch st {
	case StatusDone, StatusFailed, StatusUnavailable:
	default:
		return false, errors.New("store: finish needs a final status")
	}
	res, err := q.db.Exec(`UPDATE requests SET status=?, file_rel=NULLIF(?, ''), error_code=NULLIF(?, ''), updated_at=?
		WHERE message_id=? AND chat_jid=? AND source_id=? AND status='working'`,
		string(st), fileRel, errCode, time.Now().UnixMilli(), c.MessageID, c.ChatJID, c.SourceID)
	if err != nil {
		return false, q.failed()
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, q.failed()
	}
	return n > 0, nil
}

// ResetWorking queues again every request a crashed worker left working.
func (q *Queue) ResetWorking() error {
	if _, err := q.db.Exec(`UPDATE requests SET status='queued' WHERE status='working'`); err != nil {
		return q.failed()
	}
	return nil
}

// PurgeOutside deletes every request whose chat is not in allowed, including
// rows with no recorded chat, and returns the file paths they held so the
// caller can delete the files.
func (q *Queue) PurgeOutside(allowed []string) ([]string, error) {
	tx, err := q.db.Begin()
	if err != nil {
		return nil, q.failed()
	}
	defer func() { _ = tx.Rollback() }()
	keep := map[string]bool{}
	for _, j := range allowed {
		keep[j] = true
	}
	rows, err := tx.Query(`SELECT message_id, chat_jid, COALESCE(file_rel,'') FROM requests`)
	if err != nil {
		return nil, q.failed()
	}
	var ids []int64
	var rels []string
	for rows.Next() {
		var id int64
		var chat sql.NullString
		var rel string
		if err := rows.Scan(&id, &chat, &rel); err != nil {
			_ = rows.Close()
			return nil, q.failed()
		}
		if chat.Valid && keep[chat.String] {
			continue
		}
		ids = append(ids, id)
		if rel != "" {
			rels = append(rels, rel)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, q.failed()
	}
	_ = rows.Close()
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM requests WHERE message_id = ?`, id); err != nil {
			return nil, q.failed()
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, q.failed()
	}
	return rels, nil
}

// Path returns the file the writer was opened on.
func (w *Writer) Path() string { return w.path }

// Meta returns one meta value; ok is false when the key is absent.
func (w *Writer) Meta(key string) (value string, ok bool, err error) {
	err = w.q().QueryRow(`SELECT COALESCE(value,'') FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		w.log.Event(logx.EventStoreWrite, logx.Code(logx.CodeQueryFailed))
		return "", false, ErrStoreQuery
	}
	return value, true, nil
}

// MediaRef returns the chat, source id and media reference of one message, for
// the media worker. ErrNotFound when the id has no row.
func (w *Writer) MediaRef(messageID int64) (chatJID, sourceID, ref string, err error) {
	err = w.q().QueryRow(`SELECT chat_jid, source_id, COALESCE(media_ref,'') FROM messages WHERE id = ?`, messageID).Scan(&chatJID, &sourceID, &ref)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", ErrNotFound
	}
	if err != nil {
		w.log.Event(logx.EventStoreWrite, logx.Code(logx.CodeQueryFailed))
		return "", "", "", ErrStoreQuery
	}
	return chatJID, sourceID, ref, nil
}

// MessageIDsIn returns the row ids of every message in the given chats.
func (w *Writer) MessageIDsIn(jids []string) (map[int64]struct{}, error) {
	out := map[int64]struct{}{}
	if len(jids) == 0 {
		return out, nil
	}
	rows, err := w.q().Query(`SELECT id FROM messages WHERE chat_jid IN (`+placeholders(len(jids))+`)`, jidArgs(jids)...) //nolint:gosec // only "?" placeholders are joined; values are bound
	if err != nil {
		w.log.Event(logx.EventStoreWrite, logx.Code(logx.CodeQueryFailed))
		return nil, ErrStoreQuery
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, ErrStoreQuery
		}
		out[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, ErrStoreQuery
	}
	return out, nil
}

// DeleteChatsExcept deletes the messages and the "wm:" watermarks of every
// chat not in keep, and returns how many messages were deleted. The chat
// catalog is left alone.
func (w *Writer) DeleteChatsExcept(keep []string) (int, error) {
	if w.stage != nil {
		return 0, w.failed()
	}
	tx, err := w.db.Begin()
	if err != nil {
		return 0, w.failed()
	}
	defer func() { _ = tx.Rollback() }()
	kept := map[string]bool{}
	for _, j := range keep {
		kept[j] = true
	}
	var stale []string
	rows, err := tx.Query(`SELECT DISTINCT chat_jid FROM messages`)
	if err != nil {
		return 0, w.failed()
	}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			_ = rows.Close()
			return 0, w.failed()
		}
		if !kept[j] {
			stale = append(stale, j)
		}
	}
	_ = rows.Close()
	deleted := 0
	for _, j := range stale {
		res, err := tx.Exec(`DELETE FROM messages WHERE chat_jid = ?`, j)
		if err != nil {
			return 0, w.failed()
		}
		n, _ := res.RowsAffected()
		deleted += int(n)
	}
	mrows, err := tx.Query(`SELECT key FROM meta WHERE key LIKE 'wm:%'`)
	if err != nil {
		return 0, w.failed()
	}
	var keys []string
	for mrows.Next() {
		var k string
		if err := mrows.Scan(&k); err != nil {
			_ = mrows.Close()
			return 0, w.failed()
		}
		if !kept[strings.TrimPrefix(k, "wm:")] {
			keys = append(keys, k)
		}
	}
	_ = mrows.Close()
	for _, k := range keys {
		if _, err := tx.Exec(`DELETE FROM meta WHERE key = ?`, k); err != nil {
			return 0, w.failed()
		}
	}
	if deleted > 0 {
		if _, err := tx.Exec(markCompactPending); err != nil {
			return 0, w.failed()
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, w.failed()
	}
	return deleted, nil
}

// RevokeMissing marks as revoked, with text blanked and no media reference,
// every row of the chat sent at or after sinceMs whose source id is not in
// present. It returns how many rows changed.
func (w *Writer) RevokeMissing(chatJID string, sinceMs int64, present map[string]struct{}) (int, error) {
	rows, err := w.q().Query(`SELECT source_id FROM messages WHERE chat_jid = ? AND sent_at >= ? AND revoked = 0`, chatJID, sinceMs)
	if err != nil {
		return 0, w.failed()
	}
	var gone []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			_ = rows.Close()
			return 0, w.failed()
		}
		if _, ok := present[s]; !ok {
			gone = append(gone, s)
		}
	}
	_ = rows.Close()
	sort.Strings(gone)
	for _, s := range gone {
		if _, err := w.q().Exec(`UPDATE messages SET revoked=1, text='', has_media=0, media_ref='' WHERE chat_jid=? AND source_id=?`, chatJID, s); err != nil {
			return 0, w.failed()
		}
	}
	return len(gone), nil
}
