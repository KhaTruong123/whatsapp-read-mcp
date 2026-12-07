package desktopdb_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	_ "modernc.org/sqlite"
)

// Every name, number and text below is generated for the tests.
const (
	allowedJID  = "100000000001@g.us"
	allowedName = "Allowed Group"
	hiddenJID   = "100000000002@g.us"
	hiddenName  = "Hidden Family"
	directJID   = "300000000003@s.whatsapp.net"
	directName  = "Direct Pal"
	canary      = "CANARY-hidden-text-91"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// coreSeconds converts a time to the source's seconds-since-2001 value.
func coreSeconds(ts time.Time) float64 { return float64(ts.Unix() - 978307200) }

// tableColumns lists the synthetic Core Data tables. A column listed in
// omit is left out, to mimic a newer or older app version.
var tableColumns = []struct {
	table string
	cols  []string
}{
	{"ZWACHATSESSION", []string{"Z_PK INTEGER PRIMARY KEY", "ZCONTACTJID VARCHAR", "ZPARTNERNAME VARCHAR", "ZSESSIONTYPE INTEGER"}},
	{"ZWAMESSAGE", []string{"Z_PK INTEGER PRIMARY KEY", "ZCHATSESSION INTEGER", "ZMESSAGEDATE TIMESTAMP", "ZTEXT VARCHAR", "ZISFROMME INTEGER",
		"ZFROMJID VARCHAR", "ZGROUPMEMBER INTEGER", "ZMESSAGETYPE INTEGER", "ZPUSHNAME VARCHAR"}},
	{"ZWAGROUPMEMBER", []string{"Z_PK INTEGER PRIMARY KEY", "ZMEMBERJID VARCHAR", "ZCONTACTNAME VARCHAR", "ZFIRSTNAME VARCHAR"}},
	{"ZWAPROFILEPUSHNAME", []string{"Z_PK INTEGER PRIMARY KEY", "ZJID VARCHAR", "ZPUSHNAME VARCHAR"}},
	{"ZWAMEDIAITEM", []string{"Z_PK INTEGER PRIMARY KEY", "ZMESSAGE INTEGER", "ZTITLE VARCHAR", "ZMEDIALOCALPATH VARCHAR"}},
}

type sourceOpts struct {
	wal  bool
	omit []string // "TABLE.COLUMN" or "TABLE"
}

// source is a synthetic WhatsApp Desktop database inside a synthetic group container.
type source struct {
	t         *testing.T
	Container string
	Path      string
	db        *sql.DB
	nextMsg   int
}

func newSource(t *testing.T, o sourceOpts) *source {
	t.Helper()
	container := t.TempDir()
	if err := os.MkdirAll(filepath.Join(container, "Message"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := &source{t: t, Container: container, Path: filepath.Join(container, "ChatStorage.sqlite")}
	db, err := sql.Open("sqlite", s.Path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	s.db = db
	if o.wal {
		s.exec(`PRAGMA journal_mode=WAL`)
		s.exec(`PRAGMA wal_autocheckpoint=0`)
	}
	omitted := map[string]bool{}
	for _, x := range o.omit {
		omitted[x] = true
	}
	for _, tb := range tableColumns {
		if omitted[tb.table] {
			continue
		}
		var cols []string
		for _, c := range tb.cols {
			if !omitted[tb.table+"."+strings.Fields(c)[0]] {
				cols = append(cols, c)
			}
		}
		s.exec(fmt.Sprintf("CREATE TABLE %s (%s)", tb.table, strings.Join(cols, ", ")))
	}
	t.Cleanup(func() { _ = s.db.Close() })
	return s
}

func (s *source) exec(q string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Exec(q, args...); err != nil {
		s.t.Fatalf("fixture sql: %v", err)
	}
}

func (s *source) close() { _ = s.db.Close() }

// insert writes one row, skipping columns the synthetic table was built without.
func (s *source) insert(table string, row map[string]any) {
	s.t.Helper()
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		s.t.Fatal(err)
	}
	have := map[string]bool{}
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		have[n] = true
	}
	_ = rows.Close()
	if len(have) == 0 {
		return
	}
	var cols, marks []string
	var args []any
	for k, v := range row {
		if have[k] {
			cols = append(cols, k)
			marks = append(marks, "?")
			args = append(args, v)
		}
	}
	s.exec(fmt.Sprintf("INSERT INTO %s(%s) VALUES (%s)", table, strings.Join(cols, ","), strings.Join(marks, ",")), args...)
}

func (s *source) chat(pk int, jid, name string) {
	s.insert("ZWACHATSESSION", map[string]any{"Z_PK": pk, "ZCONTACTJID": jid, "ZPARTNERNAME": name, "ZSESSIONTYPE": 1})
}

// message inserts a text message and returns its Z_PK.
func (s *source) message(chatPk int, at time.Time, text string) int {
	s.nextMsg++
	s.insert("ZWAMESSAGE", map[string]any{"Z_PK": s.nextMsg, "ZCHATSESSION": chatPk, "ZMESSAGEDATE": coreSeconds(at), "ZTEXT": text,
		"ZISFROMME": 0, "ZFROMJID": "200000000009@s.whatsapp.net", "ZMESSAGETYPE": 0})
	return s.nextMsg
}

func (s *source) media(msgPk int, title, localPath string) {
	s.exec(`UPDATE ZWAMESSAGE SET ZMESSAGETYPE = 1, ZTEXT = '' WHERE Z_PK = ?`, msgPk)
	s.exec(`INSERT INTO ZWAMEDIAITEM(ZMESSAGE, ZTITLE, ZMEDIALOCALPATH) VALUES (?,?,?)`, msgPk, title, localPath)
}

// file writes a file under the container's Message folder.
func (s *source) file(rel string, data []byte) string {
	p := filepath.Join(s.Container, "Message", rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		s.t.Fatal(err)
	}
	return p
}

// env is a data directory plus the config that points at a source.
type env struct {
	t    *testing.T
	Dir  datadir.Dir
	Src  *source
	Log  bytes.Buffer
	Cap  int64
	jids []string
}

func newEnv(t *testing.T, src *source) *env {
	t.Helper()
	dir := datadir.At(filepath.Join(t.TempDir(), "data"))
	if err := dir.Ensure(); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, Dir: dir, Src: src}
}

func (e *env) allow(jids ...string) {
	e.t.Helper()
	e.jids = jids
	l := allowlist.List{Version: 1}
	for _, j := range jids {
		l.Chats = append(l.Chats, allowlist.Entry{JID: j, Label: j, AddedAt: "2026-12-08T10:00:00+07:00"})
	}
	if err := allowlist.Save(e.Dir.AllowlistFile(), l); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) run() (desktopdb.Result, error) {
	e.t.Helper()
	log := logx.New(&e.Log)
	return desktopdb.Run(desktopdb.Config{
		SourcePath:    e.Src.Path,
		Container:     e.Src.Container,
		Dir:           e.Dir,
		Gate:          access.NewGate(e.Dir.AllowlistFile(), log),
		Log:           log,
		Now:           func() time.Time { return now },
		MaxMediaBytes: e.Cap,
	})
}

func (e *env) mustRun() desktopdb.Result {
	e.t.Helper()
	r, err := e.run()
	if err != nil {
		e.t.Fatalf("sync failed: state=%s err=%v", r.State, err)
	}
	return r
}

// local opens messages.db read-only for assertions.
func (e *env) local() *sql.DB {
	e.t.Helper()
	db, err := store.OpenReadOnly(e.Dir.MessagesDB(), 2000)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = db.Close() })
	return db
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.local().QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) meta(key string) string {
	e.t.Helper()
	var v sql.NullString
	err := e.local().QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err != nil && err != sql.ErrNoRows {
		e.t.Fatal(err)
	}
	return v.String
}

func (e *env) queue() *store.Queue {
	e.t.Helper()
	q, err := store.OpenQueue(e.Dir.MediaQueueDB(), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = q.Close() })
	return q
}

func (e *env) messageID(chat, srcID string) int64 {
	e.t.Helper()
	var id int64
	if err := e.local().QueryRow(`SELECT id FROM messages WHERE chat_jid=? AND source_id=?`, chat, srcID).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) mediaFiles() []string {
	entries, _ := os.ReadDir(e.Dir.Join("media"))
	var out []string
	for _, en := range entries {
		out = append(out, en.Name())
	}
	return out
}

// twoChats seeds the standard source: an allowed group with 3 messages and a
// hidden group with 2, one of them carrying the canary.
func twoChats(t *testing.T, o sourceOpts) *source {
	s := newSource(t, o)
	s.chat(1, allowedJID, allowedName)
	s.chat(2, hiddenJID, hiddenName)
	s.message(1, now.Add(-72*time.Hour), "allowed one")
	s.message(1, now.Add(-48*time.Hour), "allowed two")
	s.message(1, now.Add(-24*time.Hour), "allowed three")
	s.message(2, now.Add(-48*time.Hour), canary)
	s.message(2, now.Add(-24*time.Hour), "hidden two")
	return s
}
