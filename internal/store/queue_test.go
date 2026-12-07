package store_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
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
		if err := q.Enqueue(42); err != nil {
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
		if err := q.Enqueue(i); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	if err := q.Enqueue(1000); !errors.Is(err, store.ErrQueueFull) {
		t.Fatalf("21st enqueue err = %v", err)
	}
	// An id already in the queue is still accepted: it changes nothing.
	if err := q.Enqueue(1); err != nil {
		t.Fatalf("repeat of queued id: %v", err)
	}
}

func TestResultReturnsStatusAndRelativeFile(t *testing.T) {
	q := openQueue(t)
	if _, _, ok, err := q.Result(7); ok || err != nil {
		t.Fatalf("Result for unknown id = %v, %v", ok, err)
	}
	if err := q.Enqueue(7); err != nil {
		t.Fatal(err)
	}
	st, rel, ok, err := q.Result(7)
	if err != nil || !ok || st != store.StatusQueued || rel != "" {
		t.Fatalf("Result = %q %q %v %v", st, rel, ok, err)
	}
}
