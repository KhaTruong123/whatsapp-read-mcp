// Package testfixture builds a synthetic data directory for tests. Every
// chat, sender and message here is generated; none comes from a real account.
package testfixture

import (
	"fmt"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

const (
	AllowedJID   = "100000000001@g.us"
	AllowedLabel = "Allowed Group"
	HiddenJID    = "100000000002@g.us"
	HiddenLabel  = "Hidden Family"
	// BaseTime is the Unix millisecond time of the first seeded message.
	BaseTime int64 = 1_765_000_000_000
	// SearchWord appears once in the allowed chat and once in the hidden chat.
	SearchWord = "needle"
)

// Fixture is a temp data dir with a seeded messages.db and an allowlist that
// names only the allowed chat.
type Fixture struct {
	Dir           datadir.Dir
	Gate          *access.Gate
	AllowedMedia  int64
	HiddenMedia   int64
	AllowedTotal  int
	HiddenMessage int64
}

// New seeds the fixture. Allowed Group gets 5 messages (one image, one with
// SearchWord); Hidden Family gets 3 (one image, one with SearchWord).
func New(t testing.TB, log *logx.Logger) *Fixture {
	t.Helper()
	dir := datadir.At(t.TempDir())
	if err := dir.Ensure(); err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(dir.MessagesDB(), log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(w.UpsertChat(store.Chat{JID: AllowedJID, Name: AllowedLabel, Kind: "group", LastMessageAt: BaseTime + 4000}))
	must(w.UpsertChat(store.Chat{JID: HiddenJID, Name: HiddenLabel, Kind: "group", LastMessageAt: BaseTime + 2000}))

	var recs []store.Record
	for i := 0; i < 5; i++ {
		r := store.Record{
			ChatJID: AllowedJID, SourceID: fmt.Sprintf("allowed-%d", i),
			SenderJID: "200000000001@s.whatsapp.net", SenderName: "Sender One",
			SentAt: BaseTime + int64(i)*1000, Kind: "text", Text: fmt.Sprintf("allowed message %d", i),
		}
		switch i {
		case 1:
			r.Kind, r.Text, r.FileName, r.HasMedia, r.MediaRef = "image", "", "photo-1.jpg", true, `{"k":"allowed"}`
		case 3:
			r.Text = "allowed " + SearchWord + " line"
		}
		recs = append(recs, r)
	}
	for i := 0; i < 3; i++ {
		r := store.Record{
			ChatJID: HiddenJID, SourceID: fmt.Sprintf("hidden-%d", i),
			SenderJID: "200000000002@s.whatsapp.net", SenderName: "Sender Two",
			SentAt: BaseTime + int64(i)*1000, Kind: "text", Text: fmt.Sprintf("hidden message %d", i),
		}
		switch i {
		case 0:
			r.Kind, r.Text, r.FileName, r.HasMedia, r.MediaRef = "image", "", "photo-2.jpg", true, `{"k":"hidden"}`
		case 1:
			r.Text = "hidden " + SearchWord + " line"
		}
		recs = append(recs, r)
	}
	must(w.UpsertMessages(recs))

	f := &Fixture{Dir: dir, AllowedTotal: 5}
	f.AllowedMedia, err = w.MessageID(AllowedJID, "allowed-1")
	must(err)
	f.HiddenMedia, err = w.MessageID(HiddenJID, "hidden-0")
	must(err)
	f.HiddenMessage, err = w.MessageID(HiddenJID, "hidden-2")
	must(err)

	must(allowlist.Save(dir.AllowlistFile(), allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: AllowedJID, Label: AllowedLabel, AddedAt: "2026-12-08T10:00:00+07:00"},
	}}))
	f.Gate = access.NewGate(dir.AllowlistFile(), log)
	return f
}
