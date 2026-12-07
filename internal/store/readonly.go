package store

import (
	"database/sql"
	"net/url"
)

// OpenReadOnly opens any SQLite file with mode=ro and query_only on every
// pooled connection. The ingest side uses it for the source database it must
// never change; it does not use immutable=1, so the source's write-ahead log
// is still read.
func OpenReadOnly(path string, busyMillis int) (*sql.DB, error) {
	return openDB(dsn(path, true, nil, busyMillis))
}

// OpenReadOnlyWith is OpenReadOnly plus extra SQLite URI parameters, such as
// immutable=1 or readonly_shm=1.
func OpenReadOnlyWith(path string, busyMillis int, extra url.Values) (*sql.DB, error) {
	return openDB(dsn(path, true, extra, busyMillis))
}
