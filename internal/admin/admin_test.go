package admin

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

func termIO(input string, terminal bool) (IO, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return IO{In: strings.NewReader(input), Out: out, IsTerminal: func() bool { return terminal }}, out
}

// fixtureFinder stands in for the search of WhatsApp Desktop's database: it
// answers from the synthetic fixture chats, newest first.
func fixtureFinder(words string, limit int) ([]store.CatalogEntry, error) {
	return findIn([]store.CatalogEntry{
		{JID: testfixture.AllowedJID, Name: testfixture.AllowedLabel, Kind: "group", LastMessageAt: testfixture.BaseTime + 4000},
		{JID: testfixture.HiddenJID, Name: testfixture.HiddenLabel, Kind: "group", LastMessageAt: testfixture.BaseTime + 2000},
	}, words, limit), nil
}

func findIn(all []store.CatalogEntry, words string, limit int) []store.CatalogEntry {
	terms := strings.Fields(strings.ToLower(words))
	var out []store.CatalogEntry
	for _, e := range all {
		if matchesAll(e.Name, terms) {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// allowSetup returns deps whose search is the synthetic fixture and whose
// allowlist file is a fresh empty one.
func allowSetup(t *testing.T, input string, terminal bool) (AllowDeps, *bytes.Buffer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "allowlist.json")
	io, out := termIO(input, terminal)
	return AllowDeps{
		IO: io, AllowlistPath: path,
		FindChats: fixtureFinder,
		Now:       func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC) },
		Zone:      time.UTC,
	}, out, path
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestAllowAddRefusesWithoutTerminal(t *testing.T) {
	d, out, path := allowSetup(t, "1\nALLOW\n", false)
	if code := AllowAdd(d, "group"); code != ExitNoTerminal {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "This command must be run by you in Terminal.") {
		t.Fatalf("output = %q", out.String())
	}
	if fileExists(path) {
		t.Fatal("allowlist was written without a terminal")
	}
}

func TestAllowAddRequiresTypedAllow(t *testing.T) {
	for name, input := range map[string]string{
		"wrong word": "1\nallow\n", "empty line": "1\n\n", "eof": "1\n", "yes": "1\nyes\n",
		"bad number": "9\nALLOW\n", "no number": "\n", "number eof": "",
	} {
		t.Run(name, func(t *testing.T) {
			d, _, path := allowSetup(t, input, true)
			if code := AllowAdd(d, "allowed"); code != ExitAborted {
				t.Fatalf("exit = %d", code)
			}
			if fileExists(path) {
				t.Fatal("allowlist changed on an aborted run")
			}
		})
	}
}

func TestAllowAddPicksFromCatalogByNumber(t *testing.T) {
	// "d" matches both fixture chats; the newest (Allowed Group) is number 1, Hidden Family number 2.
	d, out, path := allowSetup(t, "2\nALLOW\n", true)
	if code := AllowAdd(d, "d"); code != ExitOK {
		t.Fatalf("exit = %d, output %q", code, out.String())
	}
	l, err := allowlist.Load(path)
	if err != nil || len(l.Chats) != 1 {
		t.Fatalf("list = %+v, %v", l, err)
	}
	e := l.Chats[0]
	if e.JID != testfixture.HiddenJID || e.Label != testfixture.HiddenLabel || e.AddedAt != "2026-12-08T09:00:00Z" {
		t.Fatalf("entry = %+v", e)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
}

func TestAllowAddKeepsExistingEntries(t *testing.T) {
	d, _, path := allowSetup(t, "1\nALLOW\n", true)
	if err := allowlist.Save(path, allowlist.List{Version: 1, Chats: []allowlist.Entry{{JID: "x@g.us", Label: "Old", AddedAt: "t"}}}); err != nil {
		t.Fatal(err)
	}
	if code := AllowAdd(d, "allowed"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	l, _ := allowlist.Load(path)
	if len(l.Chats) != 2 || l.Chats[0].JID != "x@g.us" {
		t.Fatalf("list = %+v", l)
	}
}

func TestAllowAddShowsNoMessageText(t *testing.T) {
	d, out, _ := allowSetup(t, "1\nALLOW\n", true)
	AllowAdd(d, "d")
	for _, banned := range []string{"allowed message", "hidden message", testfixture.SearchWord, "photo-1.jpg"} {
		if strings.Contains(out.String(), banned) {
			t.Fatalf("output shows message content %q", banned)
		}
	}
	if !strings.Contains(out.String(), "group") || !strings.Contains(out.String(), "last message 20") {
		t.Fatalf("output lacks kind or date: %q", out.String())
	}
}

func TestAllowAddCapsMatchesAtTwenty(t *testing.T) {
	var all []store.CatalogEntry
	for i := 0; i < 30; i++ {
		all = append(all, store.CatalogEntry{JID: string(rune('a'+i%26)) + string(rune('a'+i/26)) + "@g.us", Name: "Bulk chat", Kind: "group", LastMessageAt: int64(i + 1)})
	}
	io, out := termIO("\n", true)
	d := AllowDeps{IO: io, AllowlistPath: filepath.Join(t.TempDir(), "a.json"), Zone: time.UTC,
		FindChats: func(words string, limit int) ([]store.CatalogEntry, error) { return findIn(all, words, limit), nil }}
	AllowAdd(d, "bulk")
	if n := strings.Count(out.String(), "Bulk chat"); n != MaxMatches {
		t.Fatalf("listed %d matches", n)
	}
}

func TestAllowAddStoresOnlyTheChosenChat(t *testing.T) {
	d, _, path := allowSetup(t, "1\nALLOW\n", true)
	if code := AllowAdd(d, "d"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	l, err := allowlist.Load(path)
	if err != nil || len(l.Chats) != 1 || l.Chats[0].JID != testfixture.AllowedJID {
		t.Fatalf("list = %+v, %v", l, err)
	}
}

func TestAllowAddReportsUnreadableDesktopDatabase(t *testing.T) {
	d, out, path := allowSetup(t, "1\nALLOW\n", true)
	d.FindChats = func(string, int) ([]store.CatalogEntry, error) { return nil, &FindError{State: "no_full_disk_access"} }
	if code := AllowAdd(d, "group"); code != ExitFailed {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "no_full_disk_access") || fileExists(path) {
		t.Fatalf("output = %q, allowlist written = %v", out.String(), fileExists(path))
	}
}

func seededAllowlist(t *testing.T, input string, terminal bool) (AllowDeps, *bytes.Buffer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "allowlist.json")
	if err := allowlist.Save(path, allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: "1@g.us", Label: "Alpha Team", AddedAt: "2026-12-01T00:00:00Z"},
		{JID: "2@g.us", Label: "Beta Team", AddedAt: "2026-12-02T00:00:00Z"},
	}}); err != nil {
		t.Fatal(err)
	}
	io, out := termIO(input, terminal)
	return AllowDeps{IO: io, AllowlistPath: path}, out, path
}

func TestAllowRemoveRequiresTypedAllow(t *testing.T) {
	for name, input := range map[string]string{"wrong": "1\nremove\n", "empty": "1\n\n", "eof": "1\n", "bad number": "5\nALLOW\n"} {
		t.Run(name, func(t *testing.T) {
			d, _, path := seededAllowlist(t, input, true)
			if code := AllowRemove(d, "team"); code != ExitAborted {
				t.Fatalf("exit = %d", code)
			}
			if l, _ := allowlist.Load(path); len(l.Chats) != 2 {
				t.Fatalf("list changed: %+v", l)
			}
		})
	}
}

func TestAllowRemoveRemovesPickedEntryOnly(t *testing.T) {
	d, _, path := seededAllowlist(t, "2\nALLOW\n", true)
	if code := AllowRemove(d, "team"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	l, _ := allowlist.Load(path)
	if len(l.Chats) != 1 || l.Chats[0].JID != "1@g.us" {
		t.Fatalf("list = %+v", l)
	}
}

func TestAllowRemoveRefusesWithoutTerminal(t *testing.T) {
	d, _, path := seededAllowlist(t, "1\nALLOW\n", false)
	if code := AllowRemove(d, "team"); code != ExitNoTerminal {
		t.Fatalf("exit = %d", code)
	}
	if l, _ := allowlist.Load(path); len(l.Chats) != 2 {
		t.Fatal("list changed")
	}
}

func TestAllowListWorksWithoutTerminal(t *testing.T) {
	d, out, _ := seededAllowlist(t, "", false)
	if code := AllowList(d); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"Alpha Team", "1@g.us", "2026-12-01T00:00:00Z", "Beta Team"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q: %q", want, out.String())
		}
	}
}

func TestAllowListFailsOnUnreadableFile(t *testing.T) {
	d, _, path := seededAllowlist(t, "", false)
	if err := os.Chmod(path, 0o644); err != nil { // #nosec G302 -- the test makes the file too wide on purpose
		t.Fatal(err)
	}
	if code := AllowList(d); code != ExitFailed {
		t.Fatalf("exit = %d", code)
	}
}

// ---- wipe ----

type fakeAgent struct {
	log        *[]string
	bootoutErr error
	dir        string
}

func (a *fakeAgent) Bootout() error {
	*a.log = append(*a.log, "bootout")
	return a.bootoutErr
}
func (a *fakeAgent) Remove() error {
	*a.log = append(*a.log, "remove-plist")
	return nil
}

func wipeSetup(t *testing.T, input string, terminal bool) (WipeDeps, *bytes.Buffer, *[]string) {
	t.Helper()
	root := t.TempDir()
	dir := datadir.At(filepath.Join(root, "whatsapp-read-mcp"))
	if err := dir.Ensure(); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"messages.db": "0123456789", "allowlist.json": "{}"} {
		if err := os.WriteFile(dir.Join(name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	io, out := termIO(input, terminal)
	return WipeDeps{
		IO: io, Dir: dir, ExpectedDir: dir, SupportRoot: root,
		Agent: &fakeAgent{log: &calls}, AgentLabel: "local.test.agent", PlistPath: filepath.Join(root, "agent.plist"),
	}, out, &calls
}

func TestWipeRequiresTypedConfirmation(t *testing.T) {
	for name, input := range map[string]string{"wrong": "wipe\n", "yes": "yes\n", "empty": "\n", "eof": ""} {
		t.Run(name, func(t *testing.T) {
			d, _, calls := wipeSetup(t, input, true)
			if code := Wipe(d); code != ExitAborted {
				t.Fatalf("exit = %d", code)
			}
			if !fileExists(d.Dir.MessagesDB()) || len(*calls) != 0 {
				t.Fatalf("something was removed: calls %v", *calls)
			}
		})
	}
	d, out, _ := wipeSetup(t, "WIPE\n", false)
	if code := Wipe(d); code != ExitNoTerminal || !fileExists(d.Dir.MessagesDB()) {
		t.Fatalf("no-terminal wipe: exit %d", code)
	}
	if !strings.Contains(out.String(), "must be run by you in Terminal") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestWipeRemovesDataDirAndAgent(t *testing.T) {
	d, out, calls := wipeSetup(t, "WIPE\n", true)
	if code := Wipe(d); code != ExitOK {
		t.Fatalf("exit = %d, output %q", code, out.String())
	}
	if fileExists(d.Dir.Path()) {
		t.Fatal("data folder still exists")
	}
	if strings.Join(*calls, ",") != "bootout,remove-plist" {
		t.Fatalf("calls = %v", *calls)
	}
	s := out.String()
	for _, want := range []string{d.Dir.Path(), "messages.db  (10 bytes)", "local.test.agent", d.PlistPath, "Deleted the data folder"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestWipeRefusesUnexpectedPath(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, "something-else")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*WipeDeps){
		"other folder":   func(d *WipeDeps) { d.Dir = datadir.At(other) },
		"support root":   func(d *WipeDeps) { d.Dir, d.ExpectedDir = datadir.At(d.SupportRoot), datadir.At(d.SupportRoot) },
		"outside root":   func(d *WipeDeps) { d.SupportRoot = other },
		"parent segment": func(d *WipeDeps) { d.Dir = datadir.At(d.Dir.Path() + "/../something-else") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d, out, calls := wipeSetup(t, "WIPE\n", true)
			original := d.Dir.MessagesDB()
			mutate(&d)
			if _, err := os.Stat(other); err != nil {
				t.Fatal(err)
			}
			if code := Wipe(d); code != ExitFailed {
				t.Fatalf("exit = %d, output %q", code, out.String())
			}
			if len(*calls) != 0 || !fileExists(other) || !fileExists(original) {
				t.Fatalf("something was removed: calls %v", *calls)
			}
		})
	}
}

func TestWipeRefusesSymlinkedDataDir(t *testing.T) {
	d, _, calls := wipeSetup(t, "WIPE\n", true)
	target := t.TempDir()
	link := filepath.Join(d.SupportRoot, "linked")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	d.Dir, d.ExpectedDir = datadir.At(link), datadir.At(link)
	if code := Wipe(d); code != ExitFailed || len(*calls) != 0 {
		t.Fatalf("exit = %d, calls %v", code, *calls)
	}
}

func TestWipeRunsRouteStepAfterBootoutAndBeforeDelete(t *testing.T) {
	d, _, calls := wipeSetup(t, "WIPE\n", true)
	var dirExistedAtRouteStep bool
	d.Route = RouteStep{BeforeDelete: func() error {
		*calls = append(*calls, "route-step")
		dirExistedAtRouteStep = fileExists(d.Dir.MessagesDB())
		return nil
	}}
	if code := Wipe(d); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.Join(*calls, ",") != "bootout,route-step,remove-plist" {
		t.Fatalf("calls = %v", *calls)
	}
	if !dirExistedAtRouteStep {
		t.Fatal("data folder was gone before the route step ran")
	}
}

func TestWipeContinuesWhenRouteStepFailsAndExitsTwo(t *testing.T) {
	d, out, calls := wipeSetup(t, "WIPE\n", true)
	d.Route = RouteStep{
		BeforeDelete: func() error { return errors.New("logout failed") },
		FailureNote:  "Do the manual step on the phone.",
		AfterNotes:   []string{"Remove access by hand."},
	}
	if code := Wipe(d); code != ExitPartial {
		t.Fatalf("exit = %d", code)
	}
	if fileExists(d.Dir.Path()) || strings.Join(*calls, ",") != "bootout,remove-plist" {
		t.Fatalf("local data not removed: calls %v", *calls)
	}
	for _, want := range []string{"Do the manual step on the phone.", "Remove access by hand."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestWipeDeletesNothingWhenAgentWillNotStop(t *testing.T) {
	d, _, calls := wipeSetup(t, "WIPE\n", true)
	d.Agent = &fakeAgent{log: calls, bootoutErr: errors.New("busy")}
	if code := Wipe(d); code != ExitFailed {
		t.Fatalf("exit = %d", code)
	}
	if !fileExists(d.Dir.MessagesDB()) {
		t.Fatal("data was deleted while the agent may still run")
	}
}

func TestWipeSucceedsWhenDataFolderIsAlreadyGone(t *testing.T) {
	d, _, calls := wipeSetup(t, "WIPE\n", true)
	if err := os.RemoveAll(d.Dir.Path()); err != nil {
		t.Fatal(err)
	}
	if code := Wipe(d); code != ExitOK || strings.Join(*calls, ",") != "bootout,remove-plist" {
		t.Fatalf("exit = %d, calls %v", code, *calls)
	}
}

// ---- status ----

type fakeLoaded struct {
	loaded bool
	err    error
}

func (f fakeLoaded) IsLoaded() (bool, error) { return f.loaded, f.err }

func TestStatusPrintsCountsOnly(t *testing.T) {
	const canary = "CANARY-MESSAGE-BODY-7731"
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.UpsertMessages([]store.Record{{
		ChatJID: testfixture.AllowedJID, SourceID: "canary", SenderName: "Canary Sender", SentAt: testfixture.BaseTime + 9000, Kind: "text", Text: canary,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMeta(MetaLastIngest, "1765000009000"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	io, out := termIO("", false)
	code := Status(StatusDeps{
		IO: io, Dir: f.Dir, Agent: fakeLoaded{loaded: true}, Zone: time.UTC,
		OpenCatalog: func() (StatusCatalog, error) { return store.OpenCatalog(f.Dir.MessagesDB(), nil) },
		RouteFields: func() []StatusField { return []StatusField{{"source readable", "yes"}} },
	})
	if code != ExitOK {
		t.Fatalf("exit = %d, output %q", code, out.String())
	}
	s := out.String()
	for _, want := range []string{"permissions: ok", "allowlist: 1 chat(s)", "allowed chat 1: 6 message(s), newest 2025-12-06T", "last ingest: 2025-12-06T", "background agent: loaded", "source readable: yes"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	for _, banned := range []string{canary, "Canary Sender", testfixture.AllowedLabel, testfixture.AllowedJID, "allowed message"} {
		if strings.Contains(s, banned) {
			t.Errorf("output leaks %q", banned)
		}
	}
}

func TestStatusFlagsWidePermissionsAndMissingAgent(t *testing.T) {
	f := testfixture.New(t, nil)
	if err := os.Chmod(f.Dir.MessagesDB(), 0o644); err != nil { // #nosec G302 -- the test makes the file too wide on purpose
		t.Fatal(err)
	}
	io, out := termIO("", false)
	Status(StatusDeps{
		IO: io, Dir: f.Dir, Agent: fakeLoaded{}, Zone: time.UTC,
		OpenCatalog: func() (StatusCatalog, error) { return store.OpenCatalog(f.Dir.MessagesDB(), nil) },
	})
	s := out.String()
	if !strings.Contains(s, "permissions: too wide") || !strings.Contains(s, "background agent: not loaded") || !strings.Contains(s, "last ingest: never") {
		t.Fatalf("output = %s", s)
	}
}
