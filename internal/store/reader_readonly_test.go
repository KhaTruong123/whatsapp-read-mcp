package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestReaderRejectsWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.db")
	w, err := OpenWriter(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.UpsertChat(Chat{JID: "100000000001@g.us", Name: "Allowed Group", Kind: "group"}); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	r, err := OpenReader(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()

	other := filepath.Join(t.TempDir(), "other.db")
	statements := []string{
		`INSERT INTO chats(jid, name, kind) VALUES ('x@g.us', 'x', 'group')`,
		`UPDATE chats SET name = 'changed'`,
		`DELETE FROM chats`,
		`CREATE TABLE extra(a)`,
		`ATTACH DATABASE '` + other + `' AS other`,
		`PRAGMA journal_mode=WAL`,
	}
	for _, stmt := range statements {
		if _, err := r.conn.ExecContext(context.Background(), stmt); err == nil {
			t.Errorf("reader accepted %q", stmt)
		}
	}
	var name string
	if err := r.conn.QueryRowContext(context.Background(), `SELECT name FROM chats`).Scan(&name); err != nil || name != "Allowed Group" {
		t.Fatalf("data changed or unreadable: %q %v", name, err)
	}
}
