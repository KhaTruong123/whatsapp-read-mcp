package allowlist_test

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
)

func TestLoadOnNamedPipeReturnsUnreadableInsteadOfHanging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowlist.json")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := allowlist.Load(path); done <- err }()
	select {
	case err := <-done:
		if err != allowlist.ErrUnreadable {
			t.Fatalf("Load on a pipe = %v, want ErrUnreadable", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load hung on a named pipe")
	}
}

func TestLoadSwappedForNamedPipeNeverHangs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "allowlist.json")
	if err := allowlist.Save(path, sample()); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "decoy"), 0o600); err != nil {
		t.Fatal(err)
	}
	quit := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-quit:
				return
			default:
			}
			_ = unix.RenamexNp(path, filepath.Join(dir, "decoy"), unix.RENAME_SWAP)
		}
	}()
	defer func() { close(quit); wg.Wait() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 20000; i++ {
			l, err := allowlist.Load(path)
			if err == nil && len(l.Chats) != 1 && !os.IsNotExist(err) {
				t.Errorf("Load returned a wrong list: %+v", l)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Load hung when the name was swapped for a named pipe")
	}
}
