package allowlist_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
)

func sample() allowlist.List {
	return allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: "100000000001@g.us", Label: "Allowed Group", AddedAt: "2026-12-08T10:00:00+07:00"},
	}}
}

func TestAllowlistSaveIsAtomicAndPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "allowlist.json")

	if err := allowlist.Save(path, sample()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	got, err := allowlist.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Chats) != 1 || got.Chats[0].Label != "Allowed Group" {
		t.Fatalf("round trip lost data: %+v", got)
	}

	// A second save replaces the file and leaves no temp file behind.
	second := sample()
	second.Chats = append(second.Chats, allowlist.Entry{JID: "100000000002@g.us", Label: "Second Group"})
	if err := allowlist.Save(path, second); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("dir holds %d files after save, want 1", len(entries))
	}
	got, err = allowlist.Load(path)
	if err != nil || len(got.Chats) != 2 {
		t.Fatalf("second load: %+v %v", got, err)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	got, err := allowlist.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(got.Chats) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestLoadRejectsMalformedAndWidePermissions(t *testing.T) {
	dir := t.TempDir()

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := allowlist.Load(bad); !errors.Is(err, allowlist.ErrUnreadable) {
		t.Fatalf("malformed: err = %v", err)
	}

	wide := filepath.Join(dir, "wide.json")
	if err := allowlist.Save(wide, sample()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o644); err != nil { //nolint:gosec // the test needs a wide mode
		t.Fatal(err)
	}
	if _, err := allowlist.Load(wide); !errors.Is(err, allowlist.ErrUnreadable) {
		t.Fatalf("wide permissions: err = %v", err)
	}
}

func TestLoadRefusesSymlinkedFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	if err := allowlist.Save(real, sample()); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "allowlist.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := allowlist.Load(link); !errors.Is(err, allowlist.ErrUnreadable) {
		t.Fatalf("symlink: err = %v", err)
	}
}

func TestLoadRefusesHardLinkedFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	if err := allowlist.Save(real, sample()); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "allowlist.json")
	if err := os.Link(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := allowlist.Load(link); !errors.Is(err, allowlist.ErrUnreadable) {
		t.Fatalf("hard link: err = %v", err)
	}
}

func TestLoadRefusesDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "allowlist.json")
	if err := os.Symlink(filepath.Join(dir, "missing.json"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := allowlist.Load(link); !errors.Is(err, allowlist.ErrUnreadable) {
		t.Fatalf("dangling symlink: err = %v", err)
	}
}
