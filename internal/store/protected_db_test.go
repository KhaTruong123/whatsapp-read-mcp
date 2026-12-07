package store_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// protectedDB is a synthetic WAL-mode database in a folder of its own,
// standing in for a database the helper must never write, such as the
// WhatsApp source.
type protectedDB struct {
	path  string
	dir   string
	sum   string
	names []string
}

func newProtectedDB(t *testing.T) *protectedDB {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "protected")
	if err := os.Mkdir(dir, 0o755); err != nil { //nolint:gosec // a deliberately wide mode, like a container folder
		t.Fatal(err)
	}
	p := &protectedDB{path: filepath.Join(dir, "ChatStorage.sqlite"), dir: dir}
	db, err := sql.Open("sqlite", "file:"+p.path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ZWACHATSESSION(Z_PK INTEGER PRIMARY KEY, ZPARTNERNAME TEXT);
		INSERT INTO ZWACHATSESSION VALUES (1, 'synthetic')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	p.sum, p.names = p.state(t)
	return p
}

func (p *protectedDB) state(t *testing.T) (string, []string) {
	t.Helper()
	data, err := os.ReadFile(p.path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return hex.EncodeToString(h[:]), names
}

// changed reports whether the database bytes or the folder entries differ
// from when it was made.
func (p *protectedDB) changed(t *testing.T) bool {
	t.Helper()
	sum, names := p.state(t)
	return sum != p.sum || strings.Join(names, "\n") != strings.Join(p.names, "\n")
}

func (p *protectedDB) check(t *testing.T) {
	t.Helper()
	if sum, names := p.state(t); sum != p.sum || strings.Join(names, "\n") != strings.Join(p.names, "\n") {
		t.Fatalf("the protected database changed: sum %s -> %s, entries %v -> %v", p.sum, sum, p.names, names)
	}
}
