package store_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

type opener func(path string) error

func openers() map[string]opener {
	return map[string]opener{
		"writer": func(p string) error {
			w, err := store.OpenWriter(p, nil)
			if err == nil {
				_ = w.Close()
			}
			return err
		},
		"queue": func(p string) error {
			q, err := store.OpenQueue(p, nil)
			if err == nil {
				_ = q.Close()
			}
			return err
		},
	}
}

func TestOpenRefusesLinkedDatabaseFilesAndLeavesTargetUntouched(t *testing.T) {
	for kind, open := range openers() {
		for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
			for _, hard := range []bool{false, true} {
				name := kind + suffix
				if hard {
					name += "-hard"
				}
				t.Run(name, func(t *testing.T) {
					dir := t.TempDir()
					victim := filepath.Join(t.TempDir(), "protected.bin")
					data := []byte("synthetic protected bytes")
					if err := os.WriteFile(victim, data, 0o644); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
						t.Fatal(err)
					}
					if err := os.Chmod(victim, 0o644); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
						t.Fatal(err)
					}
					path := filepath.Join(dir, "x.db")
					link := os.Symlink
					if hard {
						link = os.Link
					}
					if err := link(victim, path+suffix); err != nil {
						t.Fatal(err)
					}
					if err := open(path); !errors.Is(err, store.ErrStoreOpen) {
						t.Fatalf("open = %v, want ErrStoreOpen", err)
					}
					got, _ := os.ReadFile(victim) //nolint:gosec // temp path from the test
					if !bytes.Equal(got, data) {
						t.Fatalf("the linked file changed: %q", got)
					}
					if info, _ := os.Stat(victim); info.Mode().Perm() != 0o644 {
						t.Fatalf("the linked file mode changed to %v", info.Mode().Perm())
					}
				})
			}
		}
	}
}
