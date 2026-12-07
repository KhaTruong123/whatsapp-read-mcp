package logx_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

func TestEventWritesOneJSONLine(t *testing.T) {
	var buf bytes.Buffer
	l := logx.New(&buf)
	l.Event(logx.EventReadPage, logx.Count(logx.KeyRows, 3), logx.Dur(logx.KeyElapsed, 1500*time.Millisecond), logx.Code(logx.CodeQueryFailed))

	if strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("want one line, got %q", buf.String())
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["event"] != string(logx.EventReadPage) || got["rows"] != float64(3) || got["elapsed_ms"] != float64(1500) || got["code"] != string(logx.CodeQueryFailed) {
		t.Fatalf("unexpected line %v", got)
	}
}

func TestNilLoggerIsSafe(t *testing.T) {
	var l *logx.Logger
	l.Event(logx.EventReadPage)
}

func TestLoggerHasNoFreeTextField(t *testing.T) {
	files := parseSources(t)
	checked := 0
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() {
				continue
			}
			checked++
			for _, p := range fn.Type.Params.List {
				if id, ok := p.Type.(*ast.Ident); ok && id.Name == "string" {
					t.Errorf("exported %s takes a plain string parameter", fn.Name.Name)
				}
				if el, ok := p.Type.(*ast.Ellipsis); ok {
					if id, ok := el.Elt.(*ast.Ident); ok && (id.Name == "string" || id.Name == "any") {
						t.Errorf("exported %s takes variadic %s", fn.Name.Name, id.Name)
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("scan found no exported functions")
	}
}

func TestLogFileIsPrivateAndTruncatesAtLimit(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	l, err := logx.OpenFile(d, logx.BinaryWaMcp)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	path := d.LogFile("wa-mcp")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log file: %v %v", info, err)
	}
	for i := 0; i < 60000; i++ {
		l.Event(logx.EventReadPage, logx.Count(logx.KeyRows, i))
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > logx.MaxFileBytes {
		t.Fatalf("log grew to %d bytes, limit %d", info.Size(), logx.MaxFileBytes)
	}
	if info.Size() == 0 {
		t.Fatal("log is empty after truncation; newest events must be kept")
	}
}

// parseSources parses the non-test Go files of the current package.
func parseSources(t *testing.T) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

func linkVictim(t *testing.T) (path string, data []byte) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "protected.bin")
	data = bytes.Repeat([]byte("synthetic protected bytes "), 300000) // larger than MaxFileBytes
	if err := os.WriteFile(path, data, 0o644); err != nil {           //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	return path, data
}

func requireVictimUntouched(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path) //nolint:gosec // temp path from the test
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("the linked file changed (%d bytes, want %d): %v", len(got), len(want), err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Fatalf("the linked file mode changed to %v", info.Mode().Perm())
	}
}

func TestOpenFileRefusesSymlinkedLogFile(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	victim, data := linkVictim(t)
	if err := os.Symlink(victim, d.LogFile(string(logx.BinaryWaDesktopSync))); err != nil {
		t.Fatal(err)
	}
	if l, err := logx.OpenFile(d, logx.BinaryWaDesktopSync); err == nil {
		l.Event(logx.EventSyncStarted)
		_ = l.Close()
		t.Fatal("OpenFile followed a symlinked log file")
	}
	requireVictimUntouched(t, victim, data)
}

func TestOpenFileRefusesHardLinkedLogFile(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	victim, data := linkVictim(t)
	if err := os.Link(victim, d.LogFile(string(logx.BinaryWaDesktopSync))); err != nil {
		t.Fatal(err)
	}
	if l, err := logx.OpenFile(d, logx.BinaryWaDesktopSync); err == nil {
		l.Event(logx.EventSyncStarted)
		_ = l.Close()
		t.Fatal("OpenFile wrote through a hard linked log file")
	}
	requireVictimUntouched(t, victim, data)
}

func TestOpenFileRefusesSymlinkedLogsFolder(t *testing.T) {
	d := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := d.Ensure(); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Chmod(elsewhere, 0o755); err != nil { //nolint:gosec // a deliberately wide mode to prove it is not changed
		t.Fatal(err)
	}
	if err := os.Remove(d.Join("logs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, d.Join("logs")); err != nil {
		t.Fatal(err)
	}
	if l, err := logx.OpenFile(d, logx.BinaryWaDesktopSync); err == nil {
		_ = l.Close()
		t.Fatal("OpenFile followed a symlinked logs folder")
	}
	entries, _ := os.ReadDir(elsewhere)
	if len(entries) != 0 {
		t.Fatalf("a file was created behind the link: %v", entries)
	}
	if info, _ := os.Stat(elsewhere); info.Mode().Perm() != 0o755 {
		t.Fatalf("the linked folder mode changed to %v", info.Mode().Perm())
	}
}
