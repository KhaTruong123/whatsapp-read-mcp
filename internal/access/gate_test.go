package access_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
)

const allowedJID = "100000000001@g.us"

func newGate(t *testing.T) (*access.Gate, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "allowlist.json")
	err := allowlist.Save(path, allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: allowedJID, Label: "Allowed Group"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return access.NewGate(path, nil), path
}

func TestGateRefusesChatNotOnAllowlist(t *testing.T) {
	g, _ := newGate(t)
	for _, ref := range []string{"100000000009@g.us", "Hidden Family", "", "Allowed"} {
		if _, err := g.Scope(ref); !errors.Is(err, access.ErrChatNotAvailable) {
			t.Errorf("Scope(%q) err = %v, want ErrChatNotAvailable", ref, err)
		}
	}
}

func TestGateAcceptsJidOrExactLabel(t *testing.T) {
	g, _ := newGate(t)
	for _, ref := range []string{allowedJID, "Allowed Group", "allowed group", "ALLOWED GROUP"} {
		s, err := g.Scope(ref)
		if err != nil {
			t.Fatalf("Scope(%q): %v", ref, err)
		}
		if s.JID() != allowedJID {
			t.Errorf("Scope(%q).JID() = %q", ref, s.JID())
		}
	}
	all, err := g.AllScopes()
	if err != nil || len(all.JIDs()) != 1 || all.JIDs()[0] != allowedJID {
		t.Fatalf("AllScopes = %v, %v", all.JIDs(), err)
	}
}

func TestGateTreatsMissingAllowlistAsEmpty(t *testing.T) {
	g := access.NewGate(filepath.Join(t.TempDir(), "none.json"), nil)
	if _, err := g.Scope(allowedJID); !errors.Is(err, access.ErrChatNotAvailable) {
		t.Fatalf("Scope err = %v", err)
	}
	all, err := g.AllScopes()
	if err != nil || len(all.JIDs()) != 0 {
		t.Fatalf("AllScopes = %v, %v", all.JIDs(), err)
	}
}

func TestGateFailsClosedOnMalformedAllowlist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowlist.json")
	if err := os.WriteFile(path, []byte("[[["), 0o600); err != nil {
		t.Fatal(err)
	}
	g := access.NewGate(path, nil)
	if _, err := g.Scope(allowedJID); !errors.Is(err, access.ErrAllowlistUnreadable) {
		t.Fatalf("Scope err = %v", err)
	}
	if _, err := g.AllScopes(); !errors.Is(err, access.ErrAllowlistUnreadable) {
		t.Fatalf("AllScopes err = %v", err)
	}
}

func TestGateFailsClosedOnWidePermissions(t *testing.T) {
	g, path := newGate(t)
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // the test needs a wide mode
		t.Fatal(err)
	}
	if _, err := g.Scope(allowedJID); !errors.Is(err, access.ErrAllowlistUnreadable) {
		t.Fatalf("Scope err = %v", err)
	}
}

func TestGateReloadsAllowlistOnEveryCall(t *testing.T) {
	g, path := newGate(t)
	if _, err := g.Scope(allowedJID); err != nil {
		t.Fatal(err)
	}
	if err := allowlist.Save(path, allowlist.List{Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Scope(allowedJID); !errors.Is(err, access.ErrChatNotAvailable) {
		t.Fatalf("after removal err = %v", err)
	}
}

func TestGateRefusesAmbiguousLabel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowlist.json")
	err := allowlist.Save(path, allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: "100000000001@g.us", Label: "Twin"},
		{JID: "100000000002@g.us", Label: "twin"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	g := access.NewGate(path, nil)
	if _, err := g.Scope("TWIN"); !errors.Is(err, access.ErrChatNotAvailable) {
		t.Fatalf("ambiguous label err = %v", err)
	}
	if _, err := g.Scope("100000000002@g.us"); err != nil {
		t.Fatalf("jid still works: %v", err)
	}
}

func TestChatScopeAsSetCoversOnlyThatChat(t *testing.T) {
	g, _ := newGate(t)
	scope, err := g.Scope(allowedJID)
	if err != nil {
		t.Fatal(err)
	}
	if got := scope.AsSet().JIDs(); len(got) != 1 || got[0] != allowedJID {
		t.Fatalf("AsSet = %v", got)
	}
}
