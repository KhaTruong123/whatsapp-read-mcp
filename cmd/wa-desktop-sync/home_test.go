package main

import (
	"os/user"
	"path/filepath"
	"testing"
)

// systemEnv only builds paths; nothing is opened, so the real home is safe here.
func TestSystemEnvTakesHomeFromAccountRecordNotHOMEVariable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	e := systemEnv()
	container := filepath.Join(u.HomeDir, "Library", "Group Containers", "group.net.whatsapp.WhatsApp.shared")
	if e.Container != container || e.SourcePath != filepath.Join(container, "ChatStorage.sqlite") {
		t.Fatalf("container = %q source = %q", e.Container, e.SourcePath)
	}
	if e.Dir.Path() != filepath.Join(u.HomeDir, "Library", "Application Support", "whatsapp-read-mcp") {
		t.Fatalf("data folder = %q", e.Dir.Path())
	}
	if e.Agent.AgentsDir != filepath.Join(u.HomeDir, "Library", "LaunchAgents") {
		t.Fatalf("agents folder = %q", e.Agent.AgentsDir)
	}
}
