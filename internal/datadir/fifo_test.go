package datadir_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// swapWithFIFO swaps the name with a named pipe as fast as it can until the
// returned stop function is called.
func swapWithFIFO(t *testing.T, dir, name string) (stop func()) {
	t.Helper()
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
			_ = unix.RenamexNp(filepath.Join(dir, name), filepath.Join(dir, "decoy"), unix.RENAME_SWAP)
		}
	}()
	return func() { close(quit); wg.Wait() }
}

func TestOpenReadOnlyOnNamedPipeReturnsInsteadOfHanging(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := datadir.OpenRootAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	done := make(chan error, 1)
	go func() {
		f, err := root.OpenReadOnly("pipe")
		if f != nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a named pipe was opened as a file")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OpenReadOnly hung on a named pipe")
	}
}

func TestOpenReadOnlySwappedForNamedPipeNeverHangs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "data.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := datadir.OpenRootAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	stop := swapWithFIFO(t, dir, "data.db")
	defer stop()

	done := make(chan int, 1)
	go func() {
		regular := 0
		for i := 0; i < 20000; i++ {
			f, err := root.OpenReadOnly("data.db")
			if err == nil {
				info, serr := f.Stat()
				if serr != nil || !info.Mode().IsRegular() {
					t.Errorf("opened a file that is not regular: %v %v", info, serr)
				}
				regular++
				_ = f.Close()
			} else if !errors.Is(err, datadir.ErrLinked) && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unexpected error %v", err)
			}
		}
		done <- regular
	}()
	select {
	case n := <-done:
		t.Logf("regular opens: %d", n)
	case <-time.After(30 * time.Second):
		t.Fatal("OpenReadOnly hung when the name was swapped for a named pipe")
	}
}
