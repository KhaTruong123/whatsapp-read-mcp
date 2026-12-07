package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedGroupContainer(t *testing.T, h *harness) {
	t.Helper()
	for name, data := range map[string]string{"ChatStorage.sqlite": "synthetic", "Message/Media/a.bin": "synthetic media"} {
		p := filepath.Join(h.container, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWipePrintsFullDiskAccessReminder(t *testing.T) {
	h := newHarness(t, "WIPE\n", true, true)
	if code := h.run("wipe"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	got := h.out.String()
	for _, want := range []string{
		"Removed: LaunchAgent local.whatsapp-read-mcp.desktop-sync, " + h.Dir.Path() + " (",
		" files, ",
		" MB). WhatsApp Desktop and its data were not touched.",
		"To finish: System Settings > Privacy & Security > Full Disk Access, select wa-desktop-sync, click minus.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(h.Dir.Path()); err == nil {
		t.Fatal("data folder still exists")
	}
}

func TestWipeLeavesDesktopDataUntouched(t *testing.T) {
	h := newHarness(t, "WIPE\n", true, true)
	seedGroupContainer(t, h)
	before := treeHash(t, h.container)
	if code := h.run("wipe"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	if treeHash(t, h.container) != before {
		t.Fatal("wipe changed the Desktop app's container")
	}
}

func TestWipeRequiresTypedConfirmation(t *testing.T) {
	for name, input := range map[string]string{"lowercase": "wipe\n", "yes": "yes\n", "empty": "\n", "eof": ""} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, input, true, true)
			before := treeHash(t, h.Dir.Path())
			if code := h.run("wipe"); code == 0 {
				t.Fatal("wipe ran without the typed word")
			}
			if treeHash(t, h.Dir.Path()) != before {
				t.Fatal("data changed")
			}
			if strings.Contains(h.out.String(), "Removed:") {
				t.Fatalf("output %q", h.out.String())
			}
		})
	}
}

func TestWipeRefusesWithoutTerminal(t *testing.T) {
	h := newHarness(t, "WIPE\n", false, true)
	before := treeHash(t, h.Dir.Path())
	if code := h.run("wipe"); code != 3 {
		t.Fatalf("exit = %d", code)
	}
	if treeHash(t, h.Dir.Path()) != before {
		t.Fatal("data changed")
	}
}
