package datadir_test

import (
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// The test binary is built without the testhome tag, so the test-only
// variable is ignored too.
func TestHomeComesFromAccountRecordNotHOMEVariable(t *testing.T) {
	fake := t.TempDir()
	t.Setenv("HOME", fake)
	t.Setenv(datadir.TestHomeEnv, fake)
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	home, err := datadir.Home()
	if err != nil || home != u.HomeDir || strings.HasPrefix(home, fake) {
		t.Fatalf("home = %q %v, want the account home %q", home, err, u.HomeDir)
	}
	d, err := datadir.Default()
	if err != nil || d.Path() != filepath.Join(u.HomeDir, "Library", "Application Support", "whatsapp-read-mcp") {
		t.Fatalf("default data folder = %q %v", d.Path(), err)
	}
}
