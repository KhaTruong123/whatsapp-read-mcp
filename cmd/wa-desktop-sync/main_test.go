package main

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/launchd"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
	_ "modernc.org/sqlite"
)

func TestHelperPlistHasIntervalAndWatchPaths(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("install", "--print-plist"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	got := h.out.String()
	for _, want := range []string{
		"<key>StartInterval</key>\n\t<integer>60</integer>",
		"<key>WatchPaths</key>",
		h.Dir.Join("media-queue.db"),
		h.Dir.Join("allowlist.json"),
		"<key>GOMEMLIMIT</key>",
		"<string>/opt/test/bin/wa-desktop-sync</string>",
		"<string>sync</string>",
		"<string>Background</string>",
		launchd.LabelDesktopSync,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("plist lacks %q:\n%s", want, got)
		}
	}
	if len(h.ctl.calls) != 0 {
		t.Fatalf("print-plist called launchctl: %v", h.ctl.calls)
	}
	if _, err := os.Stat(h.Agent.AgentsDir); err == nil {
		t.Fatal("print-plist created the LaunchAgents folder")
	}
}

func TestInstallWritesPlistAndPrivateFilesIntoGivenFolders(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("install"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	if _, err := os.Stat(h.Agent.PlistPath()); err != nil {
		t.Fatalf("plist missing: %v", err)
	}
	for _, name := range []string{"media-queue.db", "allowlist.json"} {
		info, err := os.Stat(h.Dir.Join(name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s: err=%v info=%v", name, err, info)
		}
	}
	if len(h.ctl.calls) != 1 || !strings.HasPrefix(h.ctl.calls[0], "bootstrap gui/501") {
		t.Fatalf("launchctl calls = %v", h.ctl.calls)
	}
	if code := h.run("uninstall"); code != 0 {
		t.Fatalf("uninstall exit = %d", code)
	}
	if _, err := os.Stat(h.Agent.PlistPath()); err == nil {
		t.Fatal("uninstall left the plist")
	}
	if _, err := os.Stat(h.Dir.Join("allowlist.json")); err != nil {
		t.Fatal("uninstall removed data")
	}
}

func TestInstallKeepsAnExistingAllowlist(t *testing.T) {
	h := newHarness(t, "", false, true)
	before := readFile(t, h.Dir.AllowlistFile())
	if code := h.run("install"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if readFile(t, h.Dir.AllowlistFile()) != before {
		t.Fatal("install rewrote the allowlist")
	}
}

func TestAllowAddSearchesTheDesktopDatabaseAndStoresOnlyTheChoice(t *testing.T) {
	h := newHarness(t, "1\nALLOW\n", true, false)
	db, err := sql.Open("sqlite", h.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE ZWACHATSESSION (Z_PK INTEGER PRIMARY KEY, ZCONTACTJID VARCHAR, ZPARTNERNAME VARCHAR, ZSESSIONTYPE INTEGER)`,
		`CREATE TABLE ZWAMESSAGE (Z_PK INTEGER PRIMARY KEY, ZCHATSESSION INTEGER, ZMESSAGEDATE TIMESTAMP)`,
		`INSERT INTO ZWACHATSESSION VALUES (1, '100000000001@g.us', 'Synthetic Group', 1)`,
		`INSERT INTO ZWACHATSESSION VALUES (2, '100000000002@g.us', 'Other Synthetic', 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	if code := h.run("allow", "add", "synthetic group"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	list, err := allowlist.Load(h.Dir.AllowlistFile())
	if err != nil || len(list.Chats) != 1 || list.Chats[0].JID != "100000000001@g.us" {
		t.Fatalf("allowlist = %+v, %v", list, err)
	}
	if _, err := os.Stat(h.Dir.MessagesDB()); err == nil && strings.Contains(readFile(t, h.Dir.MessagesDB()), "Other Synthetic") {
		t.Fatal("a chat that was not chosen reached the store")
	}
}

func TestAllowAddSaysSoWhenTheDesktopDatabaseCannotBeRead(t *testing.T) {
	h := newHarness(t, "1\nALLOW\n", true, true)
	// The source folder cannot be read at all, as in a program without Full Disk Access.
	if err := os.Chmod(h.container, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(h.container, 0o700) }) //nolint:gosec // restoring a folder mode
	before := readFile(t, h.Dir.AllowlistFile())
	if code := h.run("allow", "add", "hidden"); code == 0 {
		t.Fatalf("exit = 0, output %q", h.out.String())
	}
	if !strings.Contains(h.out.String(), "cannot be read") || readFile(t, h.Dir.AllowlistFile()) != before {
		t.Fatalf("output %q", h.out.String())
	}
}

func TestAllowListNeedsNoTerminalAndRemoveNeedsOne(t *testing.T) {
	h := newHarness(t, "", false, true)
	if code := h.run("allow", "list"); code != 0 || !strings.Contains(h.out.String(), testfixture.AllowedJID) {
		t.Fatalf("list exit = %d output %q", code, h.out.String())
	}
	if code := h.run("allow", "remove", "allowed"); code == 0 {
		t.Fatal("remove worked without a terminal")
	}
}

func TestStatusReportsNoFullDiskAccess(t *testing.T) {
	h := newHarness(t, "", false, true)
	setMeta(t, h.Dir, map[string]string{"source_state": "no_full_disk_access", "source_degraded": "media,sender_names", "last_run_at": "1796720400000"})
	if code := h.run("status"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	got := h.out.String()
	for _, want := range []string{
		"source_state: no_full_disk_access",
		"Full Disk Access",
		"remove wa-desktop-sync from the list and add it again",
		"degraded features: media, sender_names",
		"last sync run: 2026-12-08T09:00:00Z",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
}

func TestStatusBeforeAnySyncSaysNotRunYet(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("status"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	if !strings.Contains(h.out.String(), "source_state: not run yet") {
		t.Fatalf("output %q", h.out.String())
	}
}

func TestStatusSchemaPrintsNamesOnly(t *testing.T) {
	h := newHarness(t, "", false, true)
	setMeta(t, h.Dir, map[string]string{
		"source_schema": `{"ZWAMESSAGE":["ZMESSAGEDATE","ZTEXT"],"ZWACHATSESSION":["ZCONTACTJID"]}`,
		"source_state":  "ok",
	})
	if code := h.run("status", "--schema"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	want := "ZWACHATSESSION: ZCONTACTJID\nZWAMESSAGE: ZMESSAGEDATE, ZTEXT\n"
	if h.out.String() != want {
		t.Fatalf("output = %q, want %q", h.out.String(), want)
	}
}

func TestStatusSchemaBeforeAnySyncSaysNothingRecorded(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("status", "--schema"); code == 0 {
		t.Fatalf("exit = 0, output %q", h.out.String())
	}
	if !strings.Contains(h.out.String(), "No source schema is recorded yet") {
		t.Fatalf("output %q", h.out.String())
	}
}

func TestSyncWithMissingSourceReportsStateAndLogsPeakMemory(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("sync"); code != 1 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	if !strings.Contains(h.out.String(), "state=source_not_found") {
		t.Fatalf("output %q", h.out.String())
	}
	if !strings.Contains(readFile(t, h.Dir.LogFile("wa-desktop-sync")), `"peak_rss_kb":12345`) {
		t.Fatal("log lacks the peak memory count")
	}
}

func TestSyncRunsOverSyntheticSourceAndRecordsSchema(t *testing.T) {
	h := newHarness(t, "", false, false)
	db, err := sql.Open("sqlite", h.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE ZWACHATSESSION (Z_PK INTEGER PRIMARY KEY, ZCONTACTJID VARCHAR, ZPARTNERNAME VARCHAR, ZSESSIONTYPE INTEGER)`,
		`CREATE TABLE ZWAMESSAGE (Z_PK INTEGER PRIMARY KEY, ZCHATSESSION INTEGER, ZMESSAGEDATE TIMESTAMP, ZTEXT VARCHAR, ZISFROMME INTEGER)`,
		`INSERT INTO ZWACHATSESSION VALUES (1, '100000000001@g.us', 'Synthetic Group', 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	if code := h.run("sync"); code != 0 {
		t.Fatalf("exit = %d, output %q", code, h.out.String())
	}
	h.out.Reset()
	if code := h.run("status", "--schema"); code != 0 || !strings.Contains(h.out.String(), "ZWACHATSESSION: ") {
		t.Fatalf("schema exit = %d output %q", code, h.out.String())
	}
}

func TestUnknownCommandPrintsUsage(t *testing.T) {
	h := newHarness(t, "", false, false)
	if code := h.run("frobnicate"); code != 2 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(h.out.String(), "Usage:") {
		t.Fatalf("output %q", h.out.String())
	}
}

func TestSymlinkedDataFolderIsRefused(t *testing.T) {
	h := newHarness(t, "", false, false)
	real := h.Dir.Path()
	moved := real + ".real"
	if err := os.Rename(real, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, real); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"sync"}, {"install"}} {
		if code := h.run(args...); code == 0 {
			t.Fatalf("%v accepted a symlinked data folder", args)
		}
	}
	if _, err := os.Stat(filepath.Join(moved, "messages.db")); err == nil {
		t.Fatal("a command wrote through the link")
	}
	if len(h.ctl.calls) != 0 {
		t.Fatalf("launchctl calls = %v", h.ctl.calls)
	}
}

func TestHelperBinaryRefusesWipeWithoutTerminal(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "wa-desktop-sync")
	if out, err := exec.Command("go", "build", "-tags", "testhome", "-o", bin, ".").CombinedOutput(); err != nil { //nolint:gosec // fixed arguments
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := t.TempDir()
	dataDir := filepath.Join(home, "Library", "Application Support", "whatsapp-read-mcp")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dataDir, "allowlist.json")
	if err := os.WriteFile(marker, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "wipe") //nolint:gosec // binary built by this test
	// HOME is set too, to show the binary does not take it: only the
	// test-only seam compiled in with the testhome tag moves the home folder.
	cmd.Env = []string{"HOME=/nonexistent", datadir.TestHomeEnv + "=" + home, "PATH=/usr/bin:/bin"}
	cmd.Stdin = strings.NewReader("WIPE\n")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("wipe succeeded without a terminal: %s", out)
	}
	if !strings.Contains(string(out), "This command must be run by you in Terminal.") {
		t.Fatalf("output %q", out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("wipe deleted data without a terminal")
	}
}
