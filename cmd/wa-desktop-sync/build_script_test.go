package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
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

func codesignFlags(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("codesign", "-dv", path).CombinedOutput() //nolint:gosec // fixed tool, temp path
	if err != nil {
		t.Fatalf("codesign -dv: %v\n%s", err, out)
	}
	return string(out)
}

func TestSignScriptEnablesHardenedRuntime(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codesign exists only on macOS")
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("codesign is not installed")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self) //nolint:gosec // the running test binary
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "helper")
	writeExec(t, bin, string(raw))
	if err := exec.Command("codesign", "--remove-signature", bin).Run(); err != nil { //nolint:gosec // fixed tool, temp path
		t.Fatal(err)
	}
	if out, err := exec.Command("sh", "../../scripts/sign-binary.sh", bin, "local.test.helper").CombinedOutput(); err != nil { //nolint:gosec // fixed script, temp path
		t.Fatalf("sign script: %v\n%s", err, out)
	}
	got := codesignFlags(t, bin)
	if !regexp.MustCompile(`flags=0x[0-9a-f]+\([^)]*\bruntime\b`).MatchString(got) {
		t.Fatalf("the hardened runtime flag is missing:\n%s", got)
	}
	if !strings.Contains(got, "Identifier=local.test.helper") {
		t.Fatalf("the identifier is not stable:\n%s", got)
	}
}

func TestMakefileSignsBothBinariesBeforeTheyAreInstalled(t *testing.T) {
	raw, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	mk := string(raw)
	for _, bin := range []string{"bin/wa-mcp", "bin/.wa-desktop-sync.new"} {
		if !strings.Contains(mk, "sign-binary.sh "+bin) {
			t.Errorf("Makefile does not sign %s", bin)
		}
	}
	sign := strings.Index(mk, "sign-binary.sh bin/.wa-desktop-sync.new")
	replace := strings.Index(mk, "replace-if-changed.sh")
	if sign < 0 || replace < 0 || sign > replace {
		t.Error("the helper must be signed before replace-if-changed.sh runs")
	}
}

// The testhome tag compiles in a home folder override for tests; release
// builds must never carry it.
func TestMakefileNeverBuildsWithTestHomeTag(t *testing.T) {
	raw, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "testhome") {
		t.Fatal("the Makefile builds with the testhome tag")
	}
}
