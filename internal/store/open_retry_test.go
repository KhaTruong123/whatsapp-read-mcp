package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRetryCantOpenRetriesOnlyCantOpen(t *testing.T) {
	// A directory cannot be opened as a database file: SQLITE_CANTOPEN on every try.
	dir := t.TempDir()
	tries := 0
	_, err := retryCantOpen(func() (*sql.DB, error) {
		tries++
		return openDB(dsn(dir, false, nil, 100))
	})
	if err == nil || !isCantOpen(err) {
		t.Fatalf("err = %v, want a CANTOPEN error", err)
	}
	if tries != cantOpenAttempts {
		t.Fatalf("tries = %d, want %d", tries, cantOpenAttempts)
	}

	other := errors.New("other")
	tries = 0
	if _, err := retryCantOpen(func() (*sql.DB, error) { tries++; return nil, other }); !errors.Is(err, other) || tries != 1 {
		t.Fatalf("other error: tries=%d err=%v", tries, err)
	}

	tries = 0
	p := filepath.Join(t.TempDir(), "ok.db")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := retryCantOpen(func() (*sql.DB, error) {
		tries++
		if tries < 3 {
			return nil, openDBError(dir)
		}
		return openDB(dsn(p, false, nil, 100))
	})
	if err != nil || tries != 3 {
		t.Fatalf("recovery: tries=%d err=%v", tries, err)
	}
	_ = db.Close()
}

func openDBError(dir string) error {
	_, err := openDB(dsn(dir, false, nil, 100))
	return err
}
