package store_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

func TestCatalogSearchMatchesNameWordsCaseInsensitive(t *testing.T) {
	f := testfixture.New(t, nil)
	c, err := store.OpenCatalog(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()

	got, err := c.Search("allowed GROUP", 20)
	if err != nil || len(got) != 1 || got[0].JID != testfixture.AllowedJID {
		t.Fatalf("search = %+v, %v", got, err)
	}
	got, err = c.Search("group", 20)
	if err != nil || len(got) != 1 {
		t.Fatalf("one word search = %+v, %v", got, err)
	}
	got, _ = c.Search("zzz", 20)
	if len(got) != 0 {
		t.Fatalf("unmatched search = %+v", got)
	}
	if _, err := c.Search("   ", 20); err == nil {
		t.Fatal("blank search must fail")
	}
}

func TestCatalogSearchHonoursLimit(t *testing.T) {
	f := testfixture.New(t, nil)
	c, err := store.OpenCatalog(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	got, err := c.Search("o", 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("limit 1 gave %d rows, err %v", len(got), err)
	}
}

func TestCatalogStatsAndMeta(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetMeta("last_ingest_at", "12345"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	c, err := store.OpenCatalog(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	stats, err := c.Stats([]string{testfixture.AllowedJID, "999@g.us"})
	if err != nil {
		t.Fatal(err)
	}
	if s := stats[testfixture.AllowedJID]; s.MessageCount != 5 || s.NewestAt != testfixture.BaseTime+4000 {
		t.Fatalf("stats = %+v", s)
	}
	if s := stats["999@g.us"]; s.MessageCount != 0 || s.NewestAt != 0 {
		t.Fatalf("empty stats = %+v", s)
	}
	if v, ok, err := c.Meta("last_ingest_at"); err != nil || !ok || v != "12345" {
		t.Fatalf("meta = %q %v %v", v, ok, err)
	}
	if _, ok, err := c.Meta("missing"); err != nil || ok {
		t.Fatalf("missing meta = %v %v", ok, err)
	}
}

func TestCatalogIsReadOnly(t *testing.T) {
	f := testfixture.New(t, nil)
	c, err := store.OpenCatalog(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	// The type exposes no write method; this checks the file stays unchanged after use.
	before, _ := os.ReadFile(f.Dir.MessagesDB())
	_, _ = c.Search("group", 5)
	after, _ := os.ReadFile(f.Dir.MessagesDB())
	if string(before) != string(after) {
		t.Fatal("catalog use changed messages.db")
	}
}

func TestOpenCatalogRefusesMissingFile(t *testing.T) {
	if _, err := store.OpenCatalog(filepath.Join(t.TempDir(), "none.db"), nil); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

// The MCP server and its binary must not be able to search chats without a scope.
func TestMcpServerDoesNotUseCatalog(t *testing.T) {
	roots := []string{filepath.Join("..", "mcpserver"), filepath.Join("..", "..", "cmd", "wa-mcp")}
	scanned := 0
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			path := filepath.Join(root, e.Name())
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			scanned++
			ast.Inspect(file, func(n ast.Node) bool {
				var name string
				switch v := n.(type) {
				case *ast.Ident:
					name = v.Name
				case *ast.SelectorExpr:
					name = v.Sel.Name
				}
				if name == "Catalog" || name == "OpenCatalog" {
					t.Errorf("%s uses %s", path, name)
				}
				return true
			})
		}
	}
	if scanned == 0 {
		t.Fatal("scan found no files")
	}
}
