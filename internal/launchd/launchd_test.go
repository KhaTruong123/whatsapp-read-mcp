package launchd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeCtl struct {
	loaded bool
	calls  []string
	failOn string
}

func (f *fakeCtl) rec(c string) error {
	f.calls = append(f.calls, c)
	if f.failOn == c {
		return errors.New("fake failure")
	}
	return nil
}
func (f *fakeCtl) Bootstrap(domain, plist string) error {
	if err := f.rec("bootstrap " + domain); err != nil {
		return err
	}
	f.loaded = true
	return nil
}
func (f *fakeCtl) Bootout(target string) error {
	if err := f.rec("bootout " + target); err != nil {
		return err
	}
	f.loaded = false
	return nil
}
func (f *fakeCtl) IsLoaded(string) (bool, error) { return f.loaded, nil }

func spec(route Route) Spec {
	return Spec{Route: route, Binary: "/opt/test/bin/wa-tool", DataDir: "/data/test dir & more"}
}

func TestPlistKeepAlive(t *testing.T) {
	raw, err := Render(spec(RouteBridge))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		"<string>local.whatsapp-read-mcp.bridge</string>",
		"<string>/opt/test/bin/wa-tool</string>", "<string>run</string>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>",
		"<key>ProcessType</key>\n\t<string>Background</string>",
		"<key>GOMEMLIMIT</key>\n\t\t<string>90MiB</string>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("bridge plist lacks %q", want)
		}
	}
	if strings.Contains(s, "StartInterval") || strings.Contains(s, "WatchPaths") {
		t.Error("bridge plist must not poll")
	}
}

func TestPlistIntervalAndWatchPath(t *testing.T) {
	raw, err := Render(spec(RouteDesktopSync))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		"<string>local.whatsapp-read-mcp.desktop-sync</string>", "<string>sync</string>",
		"<key>StartInterval</key>\n\t<integer>60</integer>",
		"<key>WatchPaths</key>",
		"/data/test dir &amp; more/media-queue.db", "/data/test dir &amp; more/allowlist.json",
		"<key>RunAtLoad</key>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("sync plist lacks %q", want)
		}
	}
	if strings.Contains(s, "KeepAlive") {
		t.Error("sync plist must not keep the process alive")
	}
}

func TestPlistPassesPlutilLint(t *testing.T) {
	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Skip("plutil not available")
	}
	for _, r := range []Route{RouteBridge, RouteDesktopSync} {
		raw, err := Render(spec(r))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "x.plist")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(plutil, "-lint", path).CombinedOutput(); err != nil { // #nosec G204 -- test runs plutil on its own temp file
			t.Errorf("plutil -lint %s: %v %s", r, err, out)
		}
	}
}

func TestRenderRefusesBadSpec(t *testing.T) {
	for _, s := range []Spec{
		{Route: "x", Binary: "/a", DataDir: "/b"},
		{Route: RouteBridge, Binary: "relative/bin", DataDir: "/b"},
		{Route: RouteBridge, Binary: "/a", DataDir: "relative"},
	} {
		if _, err := Render(s); err == nil {
			t.Errorf("Render(%+v) should fail", s)
		}
	}
}

func newAgent(t *testing.T, ctl *fakeCtl) (*Agent, Spec) {
	t.Helper()
	root := t.TempDir()
	sp := Spec{Route: RouteBridge, Binary: "/opt/test/bin/wa-tool", DataDir: filepath.Join(root, "data")}
	return &Agent{Label: LabelBridge, AgentsDir: filepath.Join(root, "agents"), UID: 501, Ctl: ctl}, sp
}

func TestInstallWritesPlistWith0644AndBootstraps(t *testing.T) {
	ctl := &fakeCtl{}
	a, sp := newAgent(t, ctl)
	if err := a.Install(sp); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(a.PlistPath())
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("plist stat = %v, %v", info, err)
	}
	if len(ctl.calls) != 1 || ctl.calls[0] != "bootstrap gui/501" {
		t.Fatalf("calls = %v", ctl.calls)
	}
}

func TestInstallReplacesLoadedAgent(t *testing.T) {
	ctl := &fakeCtl{loaded: true}
	a, sp := newAgent(t, ctl)
	if err := a.Install(sp); err != nil {
		t.Fatal(err)
	}
	want := []string{"bootout gui/501/" + LabelBridge, "bootstrap gui/501"}
	if strings.Join(ctl.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %v", ctl.calls)
	}
}

func TestUninstallBootsOutAndDeletesPlist(t *testing.T) {
	ctl := &fakeCtl{}
	a, sp := newAgent(t, ctl)
	if err := a.Install(sp); err != nil {
		t.Fatal(err)
	}
	ctl.calls = nil
	if err := a.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if len(ctl.calls) != 1 || !strings.HasPrefix(ctl.calls[0], "bootout ") {
		t.Fatalf("calls = %v", ctl.calls)
	}
	if _, err := os.Stat(a.PlistPath()); !os.IsNotExist(err) {
		t.Fatal("plist still exists")
	}
	if err := a.Uninstall(); err != nil {
		t.Fatalf("second uninstall should be a no-op: %v", err)
	}
}

func TestBootoutFailureIsReported(t *testing.T) {
	ctl := &fakeCtl{loaded: true, failOn: "bootout gui/501/" + LabelBridge}
	a, _ := newAgent(t, ctl)
	if err := a.Bootout(); err == nil {
		t.Fatal("expected an error")
	}
}

func TestPlistHasNoLogPaths(t *testing.T) {
	for _, route := range []Route{RouteBridge, RouteDesktopSync} {
		raw, err := Render(spec(route))
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"StandardOutPath", "StandardErrorPath", "launchd.log"} {
			if strings.Contains(string(raw), banned) {
				t.Errorf("route %v plist holds %q: launchd would open a path inside the data folder with its own rights", route, banned)
			}
		}
	}
}
