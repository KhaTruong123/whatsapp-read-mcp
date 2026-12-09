package desktopdb_test

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

func dirListing(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestSourceOpenedReadOnly(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)

	before, err := os.ReadFile(src.Path)
	if err != nil {
		t.Fatal(err)
	}
	infoBefore, _ := os.Stat(src.Path)
	listBefore := dirListing(t, src.Container)

	e.mustRun()

	after, _ := os.ReadFile(src.Path)
	infoAfter, _ := os.Stat(src.Path)
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("the source file changed during a sync")
	}
	if !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
		t.Fatal("the source file modification time changed")
	}
	if got := dirListing(t, src.Container); strings.Join(got, ",") != strings.Join(listBefore, ",") {
		t.Fatalf("files appeared next to the source: before %v after %v", listBefore, got)
	}
}

func TestSourceInWalModeReadableWithWriterOpenAndClosed(t *testing.T) {
	src := twoChats(t, sourceOpts{wal: true})
	e := newEnv(t, src)
	e.allow(allowedJID)
	// The app is running: its connection stays open and rows sit in the log.
	if r := e.mustRun(); r.Messages != 3 {
		t.Fatalf("writer open: copied %d rows, want 3", r.Messages)
	}
	src.message(1, now.Add(-time.Hour), "allowed four")
	src.close()
	if r := e.mustRun(); r.Messages < 1 {
		t.Fatalf("writer closed: copied %d rows, want at least 1", r.Messages)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 4 {
		t.Fatalf("local rows = %d, want 4", n)
	}
}

func TestUnknownSchemaStopsWithoutCopying(t *testing.T) {
	src := twoChats(t, sourceOpts{omit: []string{"ZWAMESSAGE.ZTEXT"}})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSchemaChanged) || r.State != desktopdb.StateSchemaChanged {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if n := e.count(`SELECT count(*) FROM messages`); n != 0 {
		t.Fatalf("copied %d rows from an unknown schema", n)
	}
	if got := e.meta("source_state"); got != "schema_changed" {
		t.Fatalf("source_state = %q", got)
	}
	if got := e.meta("source_missing"); got != "ZWAMESSAGE.ZTEXT" {
		t.Fatalf("source_missing = %q", got)
	}
}

func TestMissingRequiredTableNamesTheTable(t *testing.T) {
	src := twoChats(t, sourceOpts{omit: []string{"ZWACHATSESSION"}})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	if _, err := e.run(); !errors.Is(err, desktopdb.ErrSchemaChanged) {
		t.Fatalf("err = %v", err)
	}
	if got := e.meta("source_missing"); !strings.Contains(got, "ZWACHATSESSION") {
		t.Fatalf("source_missing = %q", got)
	}
}

func TestOptionalColumnMissingDegradesGracefully(t *testing.T) {
	src := twoChats(t, sourceOpts{omit: []string{"ZWAMESSAGE.ZPUSHNAME", "ZWAGROUPMEMBER", "ZWAPROFILEPUSHNAME", "ZWAMEDIAITEM"}})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("rows = %d", n)
	}
	if got := e.meta("source_state"); got != "ok" {
		t.Fatalf("source_state = %q", got)
	}
	degraded := e.meta("source_degraded")
	for _, want := range []string{"sender_names", "media"} {
		if !strings.Contains(degraded, want) {
			t.Fatalf("source_degraded = %q, want %q", degraded, want)
		}
	}
}

func TestSenderNamePreferredFromGroupMemberThenPushName(t *testing.T) {
	src := newSource(t, sourceOpts{})
	src.chat(1, allowedJID, allowedName)
	pk := src.message(1, now.Add(-time.Hour), "hello")
	src.exec(`INSERT INTO ZWAGROUPMEMBER(Z_PK, ZMEMBERJID, ZCONTACTNAME, ZFIRSTNAME) VALUES (1, '200000000009@s.whatsapp.net', 'Member Contact', 'Member')`)
	src.exec(`UPDATE ZWAMESSAGE SET ZGROUPMEMBER = 1 WHERE Z_PK = ?`, pk)
	pk2 := src.message(1, now.Add(-30*time.Minute), "again")
	src.exec(`UPDATE ZWAMESSAGE SET ZFROMJID = '200000000008@s.whatsapp.net' WHERE Z_PK = ?`, pk2)
	src.exec(`INSERT INTO ZWAPROFILEPUSHNAME(ZJID, ZPUSHNAME) VALUES ('200000000008@s.whatsapp.net', 'Pushy')`)
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	names := map[string]string{}
	rows, err := e.local().Query(`SELECT source_id, sender_name FROM messages`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, n string
		_ = rows.Scan(&id, &n)
		names[id] = n
	}
	if names["1"] != "Member Contact" || names["2"] != "Pushy" {
		t.Fatalf("sender names = %v", names)
	}
}

func TestSyncCopiesOnlyAllowlistedChats(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("allowed rows = %d", n)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, hiddenJID); n != 0 {
		t.Fatalf("hidden rows = %d", n)
	}
	raw, err := os.ReadFile(e.Dir.MessagesDB())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), canary) {
		t.Fatal("text of a chat that is not allowed reached messages.db")
	}
}

func TestCatalogHoldsOnlyAllowlistedChats(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.chat(3, directJID, directName)
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM chats`); n != 1 {
		t.Fatalf("catalog rows = %d", n)
	}
	var kind, name string
	var last int64
	if err := e.local().QueryRow(`SELECT name, kind, last_message_at FROM chats WHERE jid = ?`, allowedJID).Scan(&name, &kind, &last); err != nil {
		t.Fatal(err)
	}
	if name != allowedName || kind != "group" || last != now.Add(-24*time.Hour).UnixMilli() {
		t.Fatalf("allowed catalog row = %q %q %d", name, kind, last)
	}
	for _, jid := range []string{hiddenJID, directJID} {
		if n := e.count(`SELECT count(*) FROM chats WHERE jid = ?`, jid); n != 0 {
			t.Fatalf("catalog rows of a chat that is not allowed = %d", n)
		}
	}
	raw, err := os.ReadFile(e.Dir.MessagesDB())
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{hiddenName, directName, hiddenJID, directJID, canary} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("messages.db holds %q of a chat that is not allowed", leak)
		}
	}
}

// A store written by an older build holds the name, JID and last activity of
// every chat. The next sync removes them and compacts the file.
func TestOldCatalogRowsOfOtherChatsArePurged(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.chat(3, directJID, directName)
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	root, err := e.Dir.OpenRoot()
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriterIn(root, "messages.db", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []store.Chat{
		{JID: allowedJID, Name: allowedName, Kind: "group"},
		{JID: hiddenJID, Name: hiddenName, Kind: "group"},
		{JID: directJID, Name: directName, Kind: "direct"},
	} {
		if err := w.UpsertChat(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_ = root.Close()
	raw, _ := os.ReadFile(e.Dir.MessagesDB())
	if !strings.Contains(string(raw), hiddenName) {
		t.Fatal("test setup: the old name should be in the file before the sync")
	}

	e.mustRun()
	if n := e.count(`SELECT count(*) FROM chats`); n != 1 {
		t.Fatalf("catalog rows after the sync = %d", n)
	}
	raw, err = os.ReadFile(e.Dir.MessagesDB())
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{hiddenName, directName, hiddenJID, directJID} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("messages.db still holds %q after the purge", leak)
		}
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("allowed rows = %d", n)
	}
}

// A compaction that failed leaves the deleted names in free pages. The next
// run deletes nothing, but it must still compact.
func TestFailedCompactionIsRetriedByTheNextRun(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	root, err := e.Dir.OpenRoot()
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriterIn(root, "messages.db", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []store.Chat{
		{JID: allowedJID, Name: allowedName, Kind: "group"},
		{JID: hiddenJID, Name: hiddenName, Kind: "group"},
	} {
		if err := w.UpsertChat(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_ = root.Close()

	restore := desktopdb.SetCompactStore(func(*store.Writer) error { return errors.New("vacuum failed") })
	if _, err := e.run(); err == nil {
		restore()
		t.Fatal("the run should fail when the compaction fails")
	}
	restore()
	raw, _ := os.ReadFile(e.Dir.MessagesDB())
	if !strings.Contains(string(raw), hiddenName) {
		t.Fatal("test setup: the deleted name should still be in a free page after the failed compaction")
	}

	e.mustRun()
	raw, err = os.ReadFile(e.Dir.MessagesDB())
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{hiddenName, hiddenJID} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("messages.db still holds %q after the retry", leak)
		}
	}
}

func TestRemovedChatRowsDeleted(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID, hiddenJID)
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, hiddenJID); n != 2 {
		t.Fatalf("hidden rows before removal = %d", n)
	}
	e.allow(allowedJID)
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, hiddenJID); n != 0 {
		t.Fatalf("rows of the removed chat = %d", n)
	}
	if got := e.meta("wm:" + hiddenJID); got != "" {
		t.Fatalf("watermark of the removed chat = %q", got)
	}
	if got := e.meta("wm:" + allowedJID); got == "" {
		t.Fatal("watermark of the allowed chat is gone")
	}
}

func TestEmptyAllowlistDeletesEveryMessage(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	e.allow()
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages`); n != 0 {
		t.Fatalf("rows left = %d", n)
	}
}

func TestIncrementalSyncCopiesOnlyNewRows(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	// Move the existing rows out of the re-read window.
	src.exec(`UPDATE ZWAMESSAGE SET ZMESSAGEDATE = ZMESSAGEDATE - ?`, float64(20*24*3600))
	e := newEnv(t, src)
	e.allow(allowedJID)
	if r := e.mustRun(); r.Messages != 3 {
		t.Fatalf("first run copied %d", r.Messages)
	}
	if r := e.mustRun(); r.Messages != 0 {
		t.Fatalf("second run with no news copied %d", r.Messages)
	}
	src.message(1, now.Add(-time.Hour), "allowed new")
	if r := e.mustRun(); r.Messages != 1 {
		t.Fatalf("third run copied %d, want 1", r.Messages)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 4 {
		t.Fatalf("rows = %d", n)
	}
}

func TestNewlyAllowedChatCopiesFullHistoryInBatches(t *testing.T) {
	src := newSource(t, sourceOpts{})
	src.chat(1, allowedJID, allowedName)
	for i := 0; i < 1203; i++ {
		src.message(1, now.Add(-time.Duration(40*24+i)*time.Hour), "history")
	}
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	if r := e.mustRun(); r.Messages != 1203 {
		t.Fatalf("copied %d, want 1203", r.Messages)
	}
}

func TestEditWithinWindowUpdated(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	src.exec(`UPDATE ZWAMESSAGE SET ZTEXT = 'allowed three edited' WHERE Z_PK = 3`)
	src.exec(`UPDATE ZWAMESSAGE SET ZMESSAGEDATE = ZMESSAGEDATE - ?, ZTEXT = 'allowed one edited' WHERE Z_PK = 1`, float64(20*24*3600))
	e.mustRun()
	var text string
	if err := e.local().QueryRow(`SELECT text FROM messages WHERE source_id = '3'`).Scan(&text); err != nil || text != "allowed three edited" {
		t.Fatalf("edit inside the window: %q %v", text, err)
	}
}

func TestDeletedInSourceMarkedRevoked(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	src.exec(`DELETE FROM ZWAMESSAGE WHERE Z_PK = 2`)
	if r := e.mustRun(); r.Revoked != 1 {
		t.Fatalf("revoked = %d", r.Revoked)
	}
	var text string
	var revoked int
	if err := e.local().QueryRow(`SELECT text, revoked FROM messages WHERE source_id = '2'`).Scan(&text, &revoked); err != nil {
		t.Fatal(err)
	}
	if text != "" || revoked != 1 {
		t.Fatalf("row = %q %d", text, revoked)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("a revoked row was deleted, rows = %d", n)
	}
}

func TestCoreDataTimeConverted(t *testing.T) {
	cases := []struct {
		secs float64
		want int64
	}{
		{0, 978307200000},
		{1.5, 978307201500},
		{coreSeconds(now), now.UnixMilli()},
		{-1, 978307199000},
	}
	for _, c := range cases {
		if got := desktopdb.CoreDataToUnixMilli(c.secs); got != c.want {
			t.Errorf("CoreDataToUnixMilli(%v) = %d, want %d", c.secs, got, c.want)
		}
	}
	if got := desktopdb.UnixMilliToCoreData(now.UnixMilli()); got != coreSeconds(now) {
		t.Errorf("UnixMilliToCoreData = %v", got)
	}
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	var sent int64
	if err := e.local().QueryRow(`SELECT sent_at FROM messages WHERE source_id = '3'`).Scan(&sent); err != nil || sent != now.Add(-24*time.Hour).UnixMilli() {
		t.Fatalf("sent_at = %d %v", sent, err)
	}
}

func TestMissingSourceReportsStatus(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	if err := os.Remove(src.Path); err != nil {
		t.Fatal(err)
	}
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSourceNotFound) || r.State != desktopdb.StateSourceNotFound {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if got := e.meta("source_state"); got != "source_not_found" {
		t.Fatalf("source_state = %q", got)
	}
}

func TestPermissionDeniedReportsNoFullDiskAccess(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file modes")
	}
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	if err := os.Chmod(src.Path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(src.Path, 0o600) })
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrNoFullDiskAccess) || r.State != desktopdb.StateNoFullDiskAccess {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if got := e.meta("source_state"); got != "no_full_disk_access" {
		t.Fatalf("source_state = %q", got)
	}
}

func TestSourceSchemaNamesAreRecordedWithoutValues(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	schema := e.meta("source_schema")
	if !strings.Contains(schema, "ZWAMESSAGE") || !strings.Contains(schema, "ZMEDIALOCALPATH") {
		t.Fatalf("source_schema = %q", schema)
	}
	for _, leak := range []string{canary, allowedName, hiddenName, allowedJID} {
		if strings.Contains(schema, leak) {
			t.Fatalf("source_schema carries a value: %q", leak)
		}
	}
}

func TestLogsCarryNoMessageText(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	m := src.message(1, now.Add(-time.Hour), "log-probe-text")
	src.file("probe/log-probe-file.jpg", []byte("x"))
	src.media(m, "log-probe-title.jpg", "probe/log-probe-file.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	id := e.messageID(allowedJID, "6")
	if err := e.queue().Enqueue(id, allowedJID, "6"); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	logged := e.Log.String()
	if logged == "" {
		t.Fatal("nothing was logged")
	}
	for _, leak := range []string{canary, "log-probe", "allowed one", allowedName, hiddenName, "100000000001", "100000000002", "200000000009"} {
		if strings.Contains(logged, leak) {
			t.Fatalf("log carries %q", leak)
		}
	}
	_ = filepath.Join
}
