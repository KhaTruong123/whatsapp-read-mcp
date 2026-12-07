package datadir_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestDataDirCreatedPrivate(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	d := datadir.At(filepath.Join(t.TempDir(), "a", "b"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, d.Path()); got != 0o700 {
		t.Fatalf("data dir mode = %o, want 700", got)
	}
}

func TestFilesCreatedOwnerOnly(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	f, err := datadir.CreateFile(d.MessagesDB(), os.O_RDWR|os.O_CREATE)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if got := mode(t, d.MessagesDB()); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
}

func TestDataDirWithWidePermissionsIsTightened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(path, 0o755); err != nil { //nolint:gosec // the test needs a wide mode
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil { //nolint:gosec // the test needs a wide mode
		t.Fatal(err)
	}
	d := datadir.At(path)
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, path); got != 0o700 {
		t.Fatalf("data dir mode after Ensure = %o, want 700", got)
	}
}

func TestDefaultLivesUnderApplicationSupport(t *testing.T) {
	d, err := datadir.Default()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(d.Path()) != "whatsapp-read-mcp" || filepath.Base(filepath.Dir(d.Path())) != "Application Support" {
		t.Fatalf("unexpected default path %q", d.Path())
	}
}

func TestEnsureRefusesSymlinkedFolder(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "data")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := datadir.At(link).Ensure(); err == nil {
		t.Fatal("Ensure accepted a symlinked data folder")
	}
	if _, err := os.Stat(filepath.Join(target, "logs")); err == nil {
		t.Fatal("Ensure created folders behind the link")
	}
}

func TestRootOpenFileRefusesLinks(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "protected.bin")
	if err := os.WriteFile(victim, []byte("synthetic"), 0o644); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Symlink(victim, d.Join("sym")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, d.Join("hard")); err != nil {
		t.Fatal(err)
	}
	root, err := d.OpenRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, name := range []string{"sym", "hard"} {
		if f, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC); err == nil {
			_ = f.Close()
			t.Fatalf("%s: a link was opened", name)
		}
		if f, err := root.OpenReadOnly(name); !errors.Is(err, datadir.ErrLinked) {
			if f != nil {
				_ = f.Close()
			}
			t.Fatalf("%s: read-only open of a link = %v", name, err)
		}
	}
	if got, _ := os.ReadFile(victim); string(got) != "synthetic" { //nolint:gosec // temp path from the test
		t.Fatalf("the linked file changed: %q", got)
	}
	if got := mode(t, victim); got != 0o644 {
		t.Fatalf("the linked file mode changed to %o", got)
	}
}

func TestRootCheckSQLiteFilesNamesEveryLinkedSibling(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	root, err := d.OpenRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.CheckSQLiteFiles("x.db"); err != nil {
		t.Fatalf("absent files: %v", err)
	}
	for _, sibling := range []string{"-journal", "-wal", "-shm"} {
		if err := os.Symlink("/nonexistent", d.Join("x.db"+sibling)); err != nil {
			t.Fatal(err)
		}
		if err := root.CheckSQLiteFiles("x.db"); !errors.Is(err, datadir.ErrLinked) {
			t.Fatalf("%s: err = %v", sibling, err)
		}
		if err := os.Remove(d.Join("x.db" + sibling)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenRootRefusesSymlinkedFolder(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "data")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if r, err := datadir.At(link).OpenRoot(); err == nil {
		_ = r.Close()
		t.Fatal("OpenRoot followed a symlinked data folder")
	}
}

func TestEnsureRefusesSymlinkedLogsFolder(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Chmod(elsewhere, 0o755); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Remove(d.Join("logs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, d.Join("logs")); err != nil {
		t.Fatal(err)
	}
	if err := d.Ensure(); err == nil {
		t.Fatal("Ensure accepted a symlinked logs folder")
	}
	if got := mode(t, elsewhere); got != 0o755 {
		t.Fatalf("the linked folder mode changed to %o", got)
	}
}
