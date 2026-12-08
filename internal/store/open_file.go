package store

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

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
	db, err := retryCantOpen(func() (*sql.DB, error) {
		return openDB(dsn(descriptorPath(f), readOnly, extra, 5000))
	})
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

// cantOpenAttempts is how many times an open is tried when SQLite answers
// "unable to open database file" for a descriptor path.
const cantOpenAttempts = 5

// retryCantOpen runs open again when SQLite reports SQLITE_CANTOPEN. SQLite
// calls lstat on /dev/fd/<n> to resolve the path, and on macOS that call
// sometimes fails with EBADF for a descriptor that is open, while other
// threads of the process open or close files. The next try works. Any other
// error is returned at once.
func retryCantOpen(open func() (*sql.DB, error)) (*sql.DB, error) {
	var db *sql.DB
	var err error
	for range cantOpenAttempts {
		db, err = open()
		if err == nil || !isCantOpen(err) {
			return db, err
		}
	}
	return nil, err
}

func isCantOpen(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == 14 // SQLITE_CANTOPEN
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
//
// With a marker name, the open also guards against a run that was killed in
// the middle of a commit: quick_check cannot see a commit that was only half
// written to a file whose b-trees are still valid. The marker is created
// before the first write and removed by the caller after a clean close, so a
// marker found at open means the last run did not finish, and the file is
// emptied the same way as a damaged one.
func openStoreDB(root *datadir.Root, name, marker string, extra url.Values, log *logx.Logger) (*sql.DB, *os.File, error) {
	f, err := openStoreFile(root, name)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*sql.DB, *os.File, error) {
		_ = f.Close()
		return nil, nil, err
	}
	if marker != "" {
		if _, err := root.Raw().Lstat(marker); err == nil {
			log.Event(logx.EventStoreOpened, logx.Code(logx.CodeStoreRebuilt))
			if err := f.Truncate(0); err != nil {
				return fail(err)
			}
			if err := root.Raw().Remove(marker); err != nil {
				return fail(err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
	}
	q := url.Values{"_pragma": {"journal_mode(MEMORY)"}}
	for k, v := range extra {
		q[k] = append(q[k], v...)
	}
	db, err := openChecked(f, q)
	if err != nil && isDamage(err) {
		log.Event(logx.EventStoreOpened, logx.Code(logx.CodeStoreRebuilt))
		if terr := f.Truncate(0); terr != nil {
			return fail(terr)
		}
		db, err = openChecked(f, q)
	}
	if err != nil {
		return fail(err)
	}
	if marker != "" {
		if err := createRunMarker(root, marker); err != nil {
			_ = db.Close()
			return fail(err)
		}
	}
	return db, f, nil
}

// createRunMarker creates the marker exclusively and without following a link,
// and syncs it, so it exists on disk before the first write.
func createRunMarker(root *datadir.Root, marker string) error {
	m, err := root.Raw().OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if err := m.Sync(); err != nil {
		_ = m.Close()
		return err
	}
	return m.Close()
}

// hasWALHeader reports whether the file header says the database is in WAL
// format (file format version bytes 18 and 19 are 2). SQLite would then look
// for /dev/fd/<n>-wal and fail to open, so the file is treated as damaged.
func hasWALHeader(f *os.File) bool {
	var h [20]byte
	if n, _ := f.ReadAt(h[:], 0); n < len(h) {
		return false
	}
	return h[18] == 2 || h[19] == 2
}

func openChecked(f *os.File, q url.Values) (*sql.DB, error) {
	if hasWALHeader(f) {
		return nil, errDamaged
	}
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
