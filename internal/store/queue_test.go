package store_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	_ "modernc.org/sqlite"
)

func openQueue(t *testing.T) *store.Queue {
	t.Helper()
	q, err := store.OpenQueue(filepath.Join(t.TempDir(), "media-queue.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.Close() })
	return q
}

func TestEnqueueIsIdempotent(t *testing.T) {
	q := openQueue(t)
	for i := 0; i < 3; i++ {
		if err := q.Enqueue(42, "c", "s"); err != nil {
			t.Fatal(err)
		}
	}
	n, err := q.PendingCount()
	if err != nil || n != 1 {
		t.Fatalf("pending = %d, %v", n, err)
	}
	st, ok, err := q.Status(42)
	if err != nil || !ok || st != store.StatusQueued {
		t.Fatalf("status = %q %v %v", st, ok, err)
	}
	if _, ok, _ := q.Status(43); ok {
		t.Fatal("status reported a row that was never enqueued")
	}
}

func TestEnqueueRefusesBeyondTwentyPending(t *testing.T) {
	q := openQueue(t)
	for i := int64(1); i <= store.MaxPendingMedia; i++ {
		if err := q.Enqueue(i, "c", "s"); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	if err := q.Enqueue(1000, "c", "s"); !errors.Is(err, store.ErrQueueFull) {
		t.Fatalf("21st enqueue err = %v", err)
	}
	// An id already in the queue is still accepted: it changes nothing.
	if err := q.Enqueue(1, "c", "s"); err != nil {
		t.Fatalf("repeat of queued id: %v", err)
	}
}

func TestResultReturnsStatusAndRelativeFile(t *testing.T) {
	q := openQueue(t)
	if _, ok, err := q.Result(7); ok || err != nil {
		t.Fatalf("Result for unknown id = %v, %v", ok, err)
	}
	if err := q.Enqueue(7, "c", "s"); err != nil {
		t.Fatal(err)
	}
	req, ok, err := q.Result(7)
	if err != nil || !ok || req.Status != store.StatusQueued || req.FileRel != "" || !req.Matches("c", "s") {
		t.Fatalf("Result = %+v %v %v", req, ok, err)
	}
}

func TestEnqueueForDifferentMessageReplacesOldRequest(t *testing.T) {
	q := openQueue(t)
	if err := q.Enqueue(9, "chat-a", "src-a"); err != nil {
		t.Fatal(err)
	}
	// Mark done with a file, then ask for another message that has the same id.
	if err := q.Enqueue(9, "chat-b", "src-b"); err != nil {
		t.Fatal(err)
	}
	req, ok, err := q.Result(9)
	if err != nil || !ok || req.Matches("chat-a", "src-a") || !req.Matches("chat-b", "src-b") || req.Status != store.StatusQueued || req.FileRel != "" {
		t.Fatalf("Result = %+v %v %v", req, ok, err)
	}
}

func TestOpenQueueUpgradesOldFileAndKeepsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "media-queue.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE requests (message_id INTEGER PRIMARY KEY, requested_at INTEGER, status TEXT, file_rel TEXT, error_code TEXT, updated_at INTEGER);
		INSERT INTO requests(message_id, requested_at, status, file_rel, updated_at) VALUES (5, 1, 'done', 'old.jpg', 1)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	q, err := store.OpenQueue(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	req, ok, err := q.Result(5)
	if err != nil || !ok || req.Status != store.StatusDone || req.FileRel != "old.jpg" {
		t.Fatalf("old row not kept: %+v %v %v", req, ok, err)
	}
	if req.Matches("any", "any") {
		t.Fatal("a row without identity matched a message")
	}
	if _, err := os.Stat(path + ".pre-identity.bak"); err == nil {
		t.Fatal("the upgrade copied the queue file to a backup")
	}
	if err := q.Enqueue(5, "chat-a", "src-a"); err != nil {
		t.Fatal(err)
	}
	if req, _, _ := q.Result(5); req.Status != store.StatusQueued || !req.Matches("chat-a", "src-a") {
		t.Fatalf("old row not requested again: %+v", req)
	}
}
