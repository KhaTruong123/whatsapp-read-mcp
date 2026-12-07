package launchd

import (
	"os/user"
	"path/filepath"
	"testing"
)

func TestNewAgentIgnoresHOMEVariable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAgent(RouteDesktopSync, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(u.HomeDir, "Library", "LaunchAgents"); a.AgentsDir != want {
		t.Fatalf("agents folder = %q, want %q", a.AgentsDir, want)
	}
}
