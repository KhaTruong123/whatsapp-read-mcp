package store_test

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	_ "modernc.org/sqlite"
)

func TestClaimTakesOldestQueuedAndMarksItWorking(t *testing.T) {
	q := openQueue(t)
	for _, id := range []int64{7, 3} {
		if err := q.Enqueue(id, "chat", "src"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	c, ok, err := q.Claim()
	if err != nil || !ok || c.MessageID != 7 || c.ChatJID != "chat" || c.SourceID != "src" {
		t.Fatalf("claim = %+v %v %v", c, ok, err)
	}
	if st, _, _ := q.Status(7); st != store.StatusWorking {
		t.Fatalf("claimed row is %q", st)
	}
	c2, ok, _ := q.Claim()
	if !ok || c2.MessageID != 3 {
		t.Fatalf("second claim = %+v %v", c2, ok)
	}
	if _, ok, _ := q.Claim(); ok {
		t.Fatal("claim returned a row from an empty queue")
	}
}

func TestWorkerCannotFinishReplacedRequest(t *testing.T) {
	q := openQueue(t)
	if err := q.Enqueue(9, "chat-a", "old"); err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := q.Claim()
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	// A new message took the id while the worker was busy with the old one.
	if err := q.Enqueue(9, "chat-a", "new"); err != nil {
		t.Fatal(err)
	}
	done, err := q.Finish(claimed, store.StatusDone, "9-old.jpg", "")
	if err != nil || done {
		t.Fatalf("worker finished a replaced request: %v %v", done, err)
	}
	req, _, _ := q.Result(9)
	if req.Status == store.StatusDone || req.FileRel != "" || !req.Matches("chat-a", "new") {
		t.Fatalf("replaced row was changed by the old worker: %+v", req)
	}
}

func TestFinishRecordsStatusAndFileOnlyForWorkingRows(t *testing.T) {
	q := openQueue(t)
	if err := q.Enqueue(4, "c", "s"); err != nil {
		t.Fatal(err)
	}
	claimed, _, _ := q.Claim()
	if ok, err := q.Finish(claimed, store.StatusDone, "4-a.jpg", ""); err != nil || !ok {
		t.Fatalf("finish: %v %v", ok, err)
	}
	if req, _, _ := q.Result(4); req.Status != store.StatusDone || req.FileRel != "4-a.jpg" {
		t.Fatalf("result = %+v", req)
	}
	if ok, _ := q.Finish(claimed, store.StatusFailed, "", "x"); ok {
		t.Fatal("a finished row was finished again")
	}
	if _, err := q.Finish(claimed, store.StatusQueued, "", ""); err == nil {
		t.Fatal("finish accepted a non-final status")
	}
}

func TestReplacedRowForgetsOldFilePath(t *testing.T) {
	q := openQueue(t)
	if err := q.Enqueue(2, "c", "old"); err != nil {
		t.Fatal(err)
	}
	claimed, _, _ := q.Claim()
	if ok, _ := q.Finish(claimed, store.StatusDone, "2-old.jpg", ""); !ok {
		t.Fatal("finish failed")
	}
	if err := q.Enqueue(2, "c", "new"); err != nil {
		t.Fatal(err)
	}
	if req, _, _ := q.Result(2); req.FileRel != "" || req.Status != store.StatusQueued {
		t.Fatalf("old file path survived the replace: %+v", req)
	}
}

func TestRowWithNoRecordedMessageNeverMatches(t *testing.T) {
	for _, r := range []store.Request{{}, {ChatJID: "c"}, {SourceID: "s"}} {
		if r.Matches("", "") || r.Matches("c", "s") {
			t.Fatalf("incomplete identity matched: %+v", r)
		}
	}
}

func TestPurgeOutsideDropsRowsOfChatsNotAllowed(t *testing.T) {
	q := openQueue(t)
	for id, chat := range map[int64]string{1: "keep", 2: "gone", 3: "gone"} {
		if err := q.Enqueue(id, chat, "s"); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		c, _, _ := q.Claim()
		_, _ = q.Finish(c, store.StatusDone, "file-"+strconv.FormatInt(c.MessageID, 10), "")
	}
	rels, err := q.PurgeOutside([]string{"keep"})
	if err != nil || len(rels) != 2 {
		t.Fatalf("purge = %v %v", rels, err)
	}
	if _, ok, _ := q.Status(1); !ok {
		t.Fatal("row of an allowed chat was purged")
	}
	for _, id := range []int64{2, 3} {
		if _, ok, _ := q.Status(id); ok {
			t.Fatalf("row %d of a removed chat survived", id)
		}
	}
}

func TestResetWorkingRequeuesRowsLeftByACrashedRun(t *testing.T) {
	q := openQueue(t)
	_ = q.Enqueue(1, "c", "s")
	_, _, _ = q.Claim()
	if err := q.ResetWorking(); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := q.Status(1); st != store.StatusQueued {
		t.Fatalf("status = %q", st)
	}
}

func TestOpenReadOnlyRefusesWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	w, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Exec(`CREATE TABLE t(a)`); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	db, err := store.OpenReadOnly(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT INTO t VALUES (1)`); err == nil {
		t.Fatal("write through the read-only opener succeeded")
	}
	if _, err := db.Exec(`CREATE TABLE u(a)`); err == nil {
		t.Fatal("schema change through the read-only opener succeeded")
	}
}

func openWriter(t *testing.T) *store.Writer {
	t.Helper()
	w, err := store.OpenWriter(filepath.Join(t.TempDir(), "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestWriterDeleteChatsExceptRemovesRowsAndWatermarks(t *testing.T) {
	w := openWriter(t)
	_ = w.UpsertMessages([]store.Record{
		{ChatJID: "a", SourceID: "1", Kind: "text"},
		{ChatJID: "b", SourceID: "1", Kind: "text"},
		{ChatJID: "b", SourceID: "2", Kind: "text"},
	})
	_ = w.SetMeta("wm:a", "5")
	_ = w.SetMeta("wm:b", "9")
	n, err := w.DeleteChatsExcept([]string{"a"})
	if err != nil || n != 2 {
		t.Fatalf("deleted = %d %v", n, err)
	}
	if _, ok, _ := w.Meta("wm:b"); ok {
		t.Fatal("watermark of a removed chat survived")
	}
	if v, ok, _ := w.Meta("wm:a"); !ok || v != "5" {
		t.Fatal("watermark of an allowed chat was removed")
	}
	if _, err := w.MessageID("b", "1"); err == nil {
		t.Fatal("row of a removed chat survived")
	}
}

func TestWriterRevokeMissingBlanksOnlyRowsInWindow(t *testing.T) {
	w := openWriter(t)
	_ = w.UpsertMessages([]store.Record{
		{ChatJID: "a", SourceID: "old", Kind: "text", Text: "t1", SentAt: 100},
		{ChatJID: "a", SourceID: "kept", Kind: "text", Text: "t2", SentAt: 1000},
		{ChatJID: "a", SourceID: "vanished", Kind: "image", Text: "t3", SentAt: 1100, HasMedia: true, MediaRef: "x/y.jpg"},
	})
	n, err := w.RevokeMissing("a", 500, map[string]struct{}{"kept": {}})
	if err != nil || n != 1 {
		t.Fatalf("revoked = %d %v", n, err)
	}
	chat, src, ref, err := w.MediaRef(mustID(t, w, "a", "vanished"))
	if err != nil || chat != "a" || src != "vanished" || ref != "" {
		t.Fatalf("media ref of a revoked row = %q %q %q %v", chat, src, ref, err)
	}
	var text string
	var revoked int
	db, _ := store.OpenReadOnly(w.Path(), 1000)
	defer func() { _ = db.Close() }()
	_ = db.QueryRow(`SELECT text, revoked FROM messages WHERE source_id='vanished'`).Scan(&text, &revoked)
	if text != "" || revoked != 1 {
		t.Fatalf("vanished row = %q %d", text, revoked)
	}
	_ = db.QueryRow(`SELECT revoked FROM messages WHERE source_id='old'`).Scan(&revoked)
	if revoked != 0 {
		t.Fatal("a row outside the window was revoked")
	}
}

func mustID(t *testing.T, w *store.Writer, chat, src string) int64 {
	t.Helper()
	id, err := w.MessageID(chat, src)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
