package store

import (
	"os"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// prepareSQLiteFile checks that a database file and its journal siblings are
// not links, creates the file with mode 0600 when it is missing, and returns
// the path to hand to SQLite. SQLite opens by path and follows links, so
// nothing may be left for it to follow.
func prepareSQLiteFile(root *datadir.Root, name string) (string, error) {
	if err := root.CheckSQLiteFiles(name); err != nil {
		return "", err
	}
	f, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return "", err
	}
	_ = f.Close()
	return root.Join(name), nil
}
