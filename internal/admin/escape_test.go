package admin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

// hostileName tries to clear the screen, move the cursor, ring the bell, end
// the line early and fake a second numbered row.
const hostileName = "Team\x1b[2J\x1b[1;1H\a\r\n 9. Other chat\x9b0m"

func requireNoControlBytes(t *testing.T, out string) {
	t.Helper()
	for _, r := range out {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			t.Fatalf("output holds control character %U: %q", r, out)
		}
	}
}

func TestAllowAddShowsGroupNameControlCharactersAsText(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.UpsertChat(store.Chat{JID: "300000000001@g.us", Name: hostileName, Kind: "group", LastMessageAt: 5}); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	io, out := termIO("1\nno\n", true)
	d := AllowDeps{IO: io, AllowlistPath: filepath.Join(t.TempDir(), "a.json"), Zone: time.UTC,
		OpenCatalog: func() (ChatCatalog, error) { return store.OpenCatalog(f.Dir.MessagesDB(), nil) }}
	AllowAdd(d, "Team")
	requireNoControlBytes(t, out.String())
	if !strings.Contains(out.String(), "[U+001B]") {
		t.Fatalf("the escape character is not shown: %q", out.String())
	}
}

func TestAllowRemoveAndListShowLabelControlCharactersAsText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowlist.json")
	if err := allowlist.Save(path, allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: "1@g.us", Label: hostileName, AddedAt: "2026-12-01T00:00:00Z"},
	}}); err != nil {
		t.Fatal(err)
	}
	io, out := termIO("1\nno\n", true)
	AllowRemove(AllowDeps{IO: io, AllowlistPath: path}, "Team")
	io2, out2 := termIO("", false)
	AllowList(AllowDeps{IO: io2, AllowlistPath: path})
	for _, s := range []string{out.String(), out2.String()} {
		requireNoControlBytes(t, s)
		if !strings.Contains(s, "[U+001B]") {
			t.Fatalf("the escape character is not shown: %q", s)
		}
	}
}

func TestWipeShowsFileNameControlCharactersAsText(t *testing.T) {
	d, out, _ := wipeSetup(t, "no\n", true)
	if err := os.WriteFile(filepath.Join(d.Dir.Path(), "evil\x1b[2J\nname"), []byte("x"), 0o600); err != nil {
		t.Skip("file system refuses the name:", err)
	}
	Wipe(d)
	requireNoControlBytes(t, out.String())
	if !strings.Contains(out.String(), "evil[U+001B]") {
		t.Fatalf("the escape character is not shown: %q", out.String())
	}
}
