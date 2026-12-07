package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// damage overwrites part of a closed database file the way a crash in the
// middle of a commit without a journal can.
func damage(t *testing.T, path, how string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // path is inside the test temp directory
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	info, _ := f.Stat()
	switch how {
	case "header":
		_, err = f.WriteAt([]byte("not a database at all!"), 0)
	case "page":
		if info.Size() < 6*4096 {
			t.Fatalf("file too small to damage a middle page: %d", info.Size())
		}
		_, err = f.WriteAt(bytes.Repeat([]byte{0xA5}, 4096), info.Size()/2/4096*4096)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func fillWriter(t *testing.T, path string) {
	t.Helper()
	w, err := store.OpenWriter(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	recs := make([]store.Record, 0, 3000)
	for i := 0; i < 3000; i++ {
		recs = append(recs, store.Record{ChatJID: "a@g.us", SourceID: fmt.Sprint(i), Kind: "text", Text: fmt.Sprintf("synthetic text %08d", i), SentAt: int64(i)})
	}
	if err := w.UpsertMessages(recs); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMeta("wm:a@g.us", "3000"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
}

func fillQueue(t *testing.T, path string) {
	t.Helper()
	q, err := store.OpenQueue(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3000; i++ {
		if err := q.Enqueue(int64(i), "a@g.us", fmt.Sprint(i)); err != nil && !errors.Is(err, store.ErrQueueFull) {
			t.Fatal(err)
		}
	}
	// Push the file past a few pages with finished rows.
	for i := 0; i < 3000; i++ {
		c, ok, err := q.Claim()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			if err := q.Enqueue(int64(10000+i), "a@g.us", fmt.Sprint("x", i)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err := q.Finish(c, store.StatusUnavailable, "", "media_unavailable_with_a_long_padding_code_to_fill_pages"); err != nil {
			t.Fatal(err)
		}
	}
	_ = q.Close()
}

func TestDamagedMessagesDBIsRebuiltEmptyOnOpen(t *testing.T) {
	for _, how := range []string{"header", "page"} {
		t.Run(how, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "messages.db")
			fillWriter(t, path)
			before, _ := os.Stat(path)
			damage(t, path, how)

			var buf bytes.Buffer
			w, err := store.OpenWriter(path, logx.New(&buf))
			if err != nil {
				t.Fatalf("open of a damaged store = %v", err)
			}
			defer func() { _ = w.Close() }()
			if _, ok, err := w.Meta("wm:a@g.us"); err != nil || ok {
				t.Fatalf("the rebuilt store kept a watermark: %v %v", ok, err)
			}
			if _, err := w.MessageID("a@g.us", "1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("the rebuilt store kept a message: %v", err)
			}
			if err := w.UpsertChat(store.Chat{JID: "a@g.us", Name: "A", Kind: "group"}); err != nil {
				t.Fatal(err)
			}
			after, _ := os.Stat(path)
			if !os.SameFile(before, after) {
				t.Fatal("the store was replaced by a new file instead of rebuilt in place")
			}
			if !bytes.Contains(buf.Bytes(), []byte(`"code":"store_rebuilt"`)) {
				t.Fatalf("no rebuild event in the log: %s", buf.String())
			}
		})
	}
}

func TestDamagedQueueIsRecreatedEmptyOnOpen(t *testing.T) {
	for _, how := range []string{"header", "page"} {
		t.Run(how, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "media-queue.db")
			fillQueue(t, path)
			damage(t, path, how)
			q, err := store.OpenQueue(path, nil)
			if err != nil {
				t.Fatalf("open of a damaged queue = %v", err)
			}
			defer func() { _ = q.Close() }()
			if n, err := q.PendingCount(); err != nil || n != 0 {
				t.Fatalf("pending after rebuild = %d %v", n, err)
			}
			if err := q.Enqueue(1, "a@g.us", "s"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLockedQueueIsNotRebuilt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "media-queue.db")
	q, err := store.OpenQueue(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(7, "a@g.us", "s"); err != nil {
		t.Fatal(err)
	}
	_ = q.Close()

	holder, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := holder.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// An exclusive lock makes every other open wait and then fail as busy.
	if _, err := conn.ExecContext(context.Background(), `BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	if locked, err := store.OpenQueue(path, nil); err == nil {
		_ = locked.Close()
		t.Fatal("a queue locked by another connection opened")
	}
	_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
	_ = conn.Close()
	_ = holder.Close()

	q, err = store.OpenQueue(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	if st, ok, err := q.Status(7); err != nil || !ok || st != store.StatusQueued {
		t.Fatalf("a locked queue lost its request: %q %v %v", st, ok, err)
	}
}
