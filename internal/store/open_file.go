package store

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"golang.org/x/sys/unix"
	"modernc.org/sqlite"
)

// SQLite resolves every link in a path before it opens it, so a file that was
// checked by name can be swapped for a link before SQLite gets to it. Our own
// databases are therefore never handed to SQLite by name: the file is opened
// and checked through the data folder, and SQLite opens /dev/fd/<n> of that
// open file. There is no path left to resolve.
//
// A disk journal cannot work this way, because SQLite would look for it at
// /dev/fd/<n>-journal. The writers use an in-memory journal instead. A crash
// in the middle of a commit can then leave the file damaged, so every
// read-write open runs quick_check and empties a damaged file in place:
// messages.db is a copy of the source that the same sync fills again, and the
// media queue only loses requests that will be asked for again.

var (
	errNotDescriptor = errors.New("store: SQLite did not open the checked file")
	errDamaged       = errors.New("store: database file is damaged")
)

func descriptorPath(f *os.File) string {
	return "/dev/fd/" + strconv.FormatUint(uint64(f.Fd()), 10)
}

// openStoreFile checks that a database file and its journal siblings are not
// links and opens the file read-write, creating it with mode 0600.
func openStoreFile(root *datadir.Root, name string) (*os.File, error) {
	if err := root.CheckSQLiteFiles(name); err != nil {
		return nil, err
	}
	return root.OpenFile(name, os.O_RDWR|os.O_CREATE)
}

// openStoreFileReadOnly opens an existing database file for reading with the
// same checks, through a root on its folder.
func openStoreFileReadOnly(path string) (*os.File, error) {
	root, err := datadir.OpenRootAt(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	if err := root.CheckSQLiteFiles(name); err != nil {
		return nil, err
	}
	return root.OpenReadOnly(name)
}

// dupFile returns a second handle on the same open file, closed on exec.
func dupFile(f *os.File) (*os.File, error) {
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

// openOnDescriptor opens SQLite on a file this process holds, with at most one
// pooled connection, and confirms SQLite reports the descriptor as its file.
// The pool may reconnect later; f must stay open until the pool is closed.
func openOnDescriptor(f *os.File, readOnly bool, extra url.Values) (*sql.DB, error) {
	db, err := openDB(dsn(descriptorPath(f), readOnly, extra, 5000))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var seq int
	var name, file string
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		_ = db.Close()
		return nil, err
	}
	if file != descriptorPath(f) {
		_ = db.Close()
		return nil, errNotDescriptor
	}
	return db, nil
}

// isDamage reports whether SQLite refused the file because its content is
// damaged or not a database. Busy and permission errors are not damage.
func isDamage(err error) bool {
	if errors.Is(err, errDamaged) {
		return true
	}
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	switch se.Code() & 0xff {
	case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
		return true
	}
	return false
}

// quickCheck runs PRAGMA quick_check and returns errDamaged unless it reports ok.
func quickCheck(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA quick_check`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var results []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		results = append(results, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(results) != 1 || results[0] != "ok" {
		return errDamaged
	}
	return nil
}

// openStoreDB opens one of our read-write databases on its checked descriptor
// with an in-memory journal. A damaged file is emptied through the held handle
// and opened again, once.
func openStoreDB(root *datadir.Root, name string, extra url.Values, log *logx.Logger) (*sql.DB, *os.File, error) {
	f, err := openStoreFile(root, name)
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{"_pragma": {"journal_mode(MEMORY)"}}
	for k, v := range extra {
		q[k] = append(q[k], v...)
	}
	db, err := openChecked(f, q)
	if err != nil && isDamage(err) {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeStoreRebuilt))
		if terr := f.Truncate(0); terr != nil {
			_ = f.Close()
			return nil, nil, terr
		}
		db, err = openChecked(f, q)
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return db, f, nil
}

func openChecked(f *os.File, q url.Values) (*sql.DB, error) {
	db, err := openOnDescriptor(f, false, q)
	if err != nil {
		return nil, err
	}
	if err := quickCheck(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}
