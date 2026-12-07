package store

import "database/sql"

// OpenReadOnly opens any SQLite file with mode=ro and query_only on every
// pooled connection. The ingest side uses it for the source database it must
// never change; it does not use immutable=1, so the source's write-ahead log
// is still read.
func OpenReadOnly(path string, busyMillis int) (*sql.DB, error) {
	return openDB(dsn(path, true, nil, busyMillis))
}
