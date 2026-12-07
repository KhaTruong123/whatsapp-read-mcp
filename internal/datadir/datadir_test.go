package datadir_test

import (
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
