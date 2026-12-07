package main

import (
	"os/exec"
	"strings"
	"testing"
)

// forbiddenDependency reports whether a package path from `go list -deps`
// would give wa-mcp a WhatsApp protocol library or a route-specific ingest package.
func forbiddenDependency(pkg string) bool {
	return strings.HasPrefix(pkg, "go.mau.fi/whatsmeow") ||
		strings.Contains(pkg, "/internal/bridge") ||
		strings.Contains(pkg, "/internal/desktopdb")
}

func TestForbiddenDependencyMatchesProtocolAndIngestPackages(t *testing.T) {
	cases := map[string]bool{
		"go.mau.fi/whatsmeow":                                          true,
		"go.mau.fi/whatsmeow/store":                                    true,
		"github.com/KhaTruong123/whatsapp-read-mcp/internal/bridge":    true,
		"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb": true,
		"github.com/KhaTruong123/whatsapp-read-mcp/internal/store":     false,
		"fmt": false,
	}
	for pkg, want := range cases {
		if got := forbiddenDependency(pkg); got != want {
			t.Errorf("forbiddenDependency(%q) = %v, want %v", pkg, got, want)
		}
	}
}

func TestWaMcpDependsOnNoWhatsAppProtocolLibrary(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if forbiddenDependency(strings.TrimSpace(line)) {
			t.Errorf("wa-mcp must not depend on %s", line)
		}
	}
}
