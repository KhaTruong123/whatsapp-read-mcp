package store

import (
	"context"
)

// DeleteCatalogExcept deletes the chat rows (name, JID, last activity) of
// every chat not in keep and returns how many rows were deleted. The store
// keeps a catalog row only for a chat on the allowlist.
func (w *Writer) DeleteCatalogExcept(keep []string) (int, error) {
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
	rows, err := tx.Query(`SELECT jid FROM chats`)
	if err != nil {
		return 0, w.failed()
	}
	var stale []string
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
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, w.failed()
	}
	_ = rows.Close()
	for _, j := range stale {
		if _, err := tx.Exec(`DELETE FROM chats WHERE jid = ?`, j); err != nil {
			return 0, w.failed()
		}
	}
	if len(stale) > 0 {
		if _, err := tx.Exec(markCompactPending); err != nil {
			return 0, w.failed()
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, w.failed()
	}
	return len(stale), nil
}

// markCompactPending is run in the same transaction as a purge, so a purge
// that committed always leaves the mark behind until a compaction succeeds.
const markCompactPending = `INSERT INTO meta(key, value) VALUES ('compact_pending', '1') ON CONFLICT(key) DO UPDATE SET value='1'`

// NeedsCompact reports whether deleted rows may still sit in the database
// file: a purge committed and no compaction has succeeded since, or the file
// holds free pages. A failed compaction therefore shows up again on the next
// run, even when that run deletes nothing.
func (w *Writer) NeedsCompact() (bool, error) {
	if w.stage != nil {
		return false, w.failed()
	}
	var pending int
	if err := w.db.QueryRow(`SELECT count(*) FROM meta WHERE key = 'compact_pending'`).Scan(&pending); err != nil {
		return false, w.failed()
	}
	var free int
	if err := w.db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil {
		return false, w.failed()
	}
	return pending > 0 || free > 0, nil
}

// Compact rewrites the database file so deleted rows do not stay behind in
// free pages. It keeps SQLite's temporary files in memory, so nothing that was
// deleted is copied to disk on the way.
func (w *Writer) Compact() error {
	if w.stage != nil {
		return w.failed()
	}
	ctx := context.Background()
	conn, err := w.db.Conn(ctx)
	if err != nil {
		return w.failed()
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `PRAGMA temp_store = 2`); err != nil {
		return w.failed()
	}
	if _, err := conn.ExecContext(ctx, `VACUUM`); err != nil {
		return w.failed()
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM meta WHERE key = 'compact_pending'`); err != nil {
		return w.failed()
	}
	return nil
}
