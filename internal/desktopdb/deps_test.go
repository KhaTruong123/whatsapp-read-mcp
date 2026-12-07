package desktopdb_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func goList(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := exec.Command("go", args...).CombinedOutput() //nolint:gosec // fixed go tool arguments from this test
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.Fields(string(out))
}

func TestModuleHasNoWhatsAppProtocolLibrary(t *testing.T) {
	for _, m := range goList(t, "list", "-m", "all") {
		if strings.HasPrefix(m, "go.mau.fi/") {
			t.Errorf("module depends on %s", m)
		}
	}
}

func TestDesktopSyncHasNoNetworkStack(t *testing.T) {
	targets := []string{".", "../../cmd/wa-desktop-sync"}
	for _, target := range targets {
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("package %s is missing: %v", target, err)
		}
	}
	for _, target := range targets {
		for _, pkg := range goList(t, append([]string{"list", "-deps"}, target)...) {
			if pkg == "net/http" || pkg == "crypto/tls" || strings.HasPrefix(pkg, "go.mau.fi/") {
				t.Errorf("%s depends on %s", target, pkg)
			}
		}
	}
}
