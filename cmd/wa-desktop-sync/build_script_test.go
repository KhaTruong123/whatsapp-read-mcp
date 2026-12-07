package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func runScript(t *testing.T, candidate, dest string) {
	t.Helper()
	if out, err := exec.Command("sh", "../../scripts/replace-if-changed.sh", candidate, dest).CombinedOutput(); err != nil { //nolint:gosec // fixed script, temp paths
		t.Fatalf("script: %v\n%s", err, out)
	}
}

func writeExec(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil { //nolint:gosec // an executable test file
		t.Fatal(err)
	}
}

func TestBuildKeepsHelperBinaryWhenUnchanged(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "wa-desktop-sync")
	candidate := filepath.Join(dir, ".candidate")
	writeExec(t, dest, "same bytes")
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(dest, old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}

	writeExec(t, candidate, "same bytes")
	runScript(t, candidate, dest)
	after, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !after.ModTime().Equal(old) {
		t.Fatal("an unchanged helper was replaced")
	}
	if _, err := os.Stat(candidate); err == nil {
		t.Fatal("candidate file left behind")
	}
}

func TestBuildReplacesHelperBinaryWhenChanged(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "wa-desktop-sync")
	candidate := filepath.Join(dir, ".candidate")
	writeExec(t, dest, "old bytes")
	writeExec(t, candidate, "new bytes")
	runScript(t, candidate, dest)
	got, err := os.ReadFile(dest) //nolint:gosec // temp path from the test
	if err != nil || string(got) != "new bytes" {
		t.Fatalf("dest = %q err=%v", got, err)
	}
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("replaced helper is not executable: %v %v", info, err)
	}
}

func TestBuildCreatesHelperBinaryWhenMissing(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "wa-desktop-sync")
	candidate := filepath.Join(dir, ".candidate")
	writeExec(t, candidate, "first build")
	runScript(t, candidate, dest)
	if got, err := os.ReadFile(dest); err != nil || string(got) != "first build" { //nolint:gosec // temp path from the test
		t.Fatalf("dest = %q err=%v", got, err)
	}
}
