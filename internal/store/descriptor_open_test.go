package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

var descriptorPath = regexp.MustCompile(`^/dev/fd/[0-9]+$`)

func TestStoreFilesAreOpenedThroughTheirCheckedDescriptor(t *testing.T) {
	dir := t.TempDir()
	w, err := store.OpenWriter(filepath.Join(dir, "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if err := w.UpsertChat(store.Chat{JID: "a@g.us", Name: "A", Kind: "group"}); err != nil {
		t.Fatal(err)
	}
	file, journal, err := store.WriterDatabaseInfo(w)
	if err != nil || !descriptorPath.MatchString(file) || journal != "memory" {
		t.Fatalf("writer opened %q journal %q: %v", file, journal, err)
	}

	q, err := store.OpenQueue(filepath.Join(dir, "media-queue.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	if err := q.Enqueue(1, "a@g.us", "s1"); err != nil {
		t.Fatal(err)
	}
	file, journal, err = store.QueueDatabaseInfo(q)
	if err != nil || !descriptorPath.MatchString(file) || journal != "memory" {
		t.Fatalf("queue opened %q journal %q: %v", file, journal, err)
	}

	r, err := store.OpenReader(filepath.Join(dir, "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if file, err := store.ReaderDatabaseFile(r); err != nil || !descriptorPath.MatchString(file) {
		t.Fatalf("reader opened %q: %v", file, err)
	}

	c, err := store.OpenCatalog(filepath.Join(dir, "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if file, err := store.CatalogDatabaseFile(c); err != nil || !descriptorPath.MatchString(file) {
		t.Fatalf("catalog opened %q: %v", file, err)
	}

	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "-journal") || strings.HasSuffix(e.Name(), "-wal") {
			t.Fatalf("a journal file was left next to the store: %s", e.Name())
		}
	}
}

func TestReadOnlyOpensRefuseLinkedFileAndCreateNothingNextToTarget(t *testing.T) {
	for _, hard := range []bool{false, true} {
		for _, kind := range []string{"reader", "catalog"} {
			name := kind
			if hard {
				name += "-hard"
			}
			t.Run(name, func(t *testing.T) {
				target := newProtectedDB(t)
				path := filepath.Join(t.TempDir(), "messages.db")
				link := os.Symlink
				if hard {
					link = os.Link
				}
				if err := link(target.path, path); err != nil {
					t.Fatal(err)
				}
				var err error
				if kind == "reader" {
					var r *store.Reader
					if r, err = store.OpenReader(path, nil); err == nil {
						_ = r.Close()
					}
				} else {
					var c *store.Catalog
					if c, err = store.OpenCatalog(path, nil); err == nil {
						_ = c.Close()
					}
				}
				if !errors.Is(err, store.ErrStoreOpen) {
					t.Fatalf("open through a link = %v", err)
				}
				target.check(t)
			})
		}
	}
}

func TestWriterReaderReadsCheckedFileAfterNameIsSwappedForLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "messages.db")
	w, err := store.OpenWriter(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if err := w.UpsertChat(store.Chat{JID: "a@g.us", Name: "A", Kind: "group"}); err != nil {
		t.Fatal(err)
	}
	target := newProtectedDB(t)
	if err := os.Rename(path, filepath.Join(dir, "moved.db")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target.path, path); err != nil {
		t.Fatal(err)
	}
	r, err := w.OpenReader()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if n, err := store.ReaderChatCount(r); err != nil || n != 1 {
		t.Fatalf("reader saw %d chats: %v", n, err)
	}
	if file, err := store.ReaderDatabaseFile(r); err != nil || !descriptorPath.MatchString(file) {
		t.Fatalf("reader opened %q: %v", file, err)
	}
	target.check(t)
}
