package store_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

func TestOpenReaderOnNamedPipeReturnsInsteadOfHanging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.db")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		r, err := store.OpenReader(path, nil)
		if r != nil {
			_ = r.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, store.ErrStoreOpen) {
			t.Fatalf("OpenReader on a pipe = %v, want ErrStoreOpen", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OpenReader hung on a named pipe")
	}
}

func makeWALDatabase(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{`PRAGMA journal_mode=WAL`, `CREATE TABLE t(a)`, `INSERT INTO t VALUES (1)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWALFormatMessagesDBIsRebuiltEmptyOnOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "messages.db")
	makeWALDatabase(t, path)
	before, _ := os.Stat(path)

	var buf bytes.Buffer
	for run := 0; run < 2; run++ {
		w, err := store.OpenWriter(path, logx.New(&buf))
		if err != nil {
			t.Fatalf("run %d: open of a WAL-format store = %v", run, err)
		}
		if err := w.UpsertChat(store.Chat{JID: "a@g.us", Name: "A", Kind: "group"}); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) {
		t.Fatal("the store was replaced instead of emptied in place")
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"code":"store_rebuilt"`)) {
		t.Fatalf("no rebuild event in the log: %s", buf.String())
	}
	if _, err := os.Lstat(path + "-wal"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a -wal file was left: %v", err)
	}
}

func TestWALFormatQueueIsRebuiltEmptyOnOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "media-queue.db")
	makeWALDatabase(t, path)
	q, err := store.OpenQueue(path, nil)
	if err != nil {
		t.Fatalf("open of a WAL-format queue = %v", err)
	}
	defer func() { _ = q.Close() }()
	if err := q.Enqueue(1, "a@g.us", "s"); err != nil {
		t.Fatal(err)
	}
}
