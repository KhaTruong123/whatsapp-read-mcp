package store

import (
	"context"
	"database/sql"
)

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func databaseInfo(q rowQuerier) (file, journal string, err error) {
	var seq int
	var name string
	if err = q.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		return "", "", err
	}
	err = q.QueryRow(`PRAGMA journal_mode`).Scan(&journal)
	return file, journal, err
}

// WriterDatabaseInfo returns the file SQLite opened for the writer and its
// journal mode.
func WriterDatabaseInfo(w *Writer) (file, journal string, err error) { return databaseInfo(w.db) }

// QueueDatabaseInfo is WriterDatabaseInfo for the queue.
func QueueDatabaseInfo(q *Queue) (file, journal string, err error) { return databaseInfo(q.db) }

// CatalogDatabaseFile returns the file SQLite opened for the catalog.
func CatalogDatabaseFile(c *Catalog) (string, error) {
	file, _, err := databaseInfo(c.db)
	return file, err
}

// ReaderDatabaseFile returns the file SQLite opened for the reader.
func ReaderDatabaseFile(r *Reader) (string, error) {
	var seq int
	var name, file string
	err := r.conn.QueryRowContext(context.Background(), `PRAGMA database_list`).Scan(&seq, &name, &file)
	return file, err
}

// ReaderChatCount counts catalog rows without a scope, for tests only.
func ReaderChatCount(r *Reader) (int, error) {
	var n int
	err := r.conn.QueryRowContext(context.Background(), `SELECT count(*) FROM chats`).Scan(&n)
	return n, err
}
