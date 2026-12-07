package store_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

func openReader(t *testing.T, f *testfixture.Fixture, log *logx.Logger) *store.Reader {
	t.Helper()
	r, err := store.OpenReader(f.Dir.MessagesDB(), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func allowedScope(t *testing.T, f *testfixture.Fixture) access.ChatScope {
	t.Helper()
	s, err := f.Gate.Scope(testfixture.AllowedLabel)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func allScopes(t *testing.T, f *testfixture.Fixture) access.ScopeSet {
	t.Helper()
	s, err := f.Gate.AllScopes()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReaderOpensWhileWriterHoldsConnection(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()

	r := openReader(t, f, nil)
	page, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 10)
	if err != nil || len(page) != 5 {
		t.Fatalf("page = %d rows, err %v", len(page), err)
	}
}

func TestReaderOpensAfterWriterClosed(t *testing.T) {
	f := testfixture.New(t, nil) // the fixture closes its writer before returning
	r := openReader(t, f, nil)
	if _, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 1); err != nil {
		t.Fatal(err)
	}
}

func TestReaderFailsToOpenMissingFile(t *testing.T) {
	f := testfixture.New(t, nil)
	if _, err := store.OpenReader(f.Dir.Join("absent.db"), nil); !errors.Is(err, store.ErrStoreOpen) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadPageKeysetOrdering(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 12 extra rows share one timestamp so only the id can order them.
	var recs []store.Record
	for i := 0; i < 12; i++ {
		recs = append(recs, store.Record{ChatJID: testfixture.AllowedJID, SourceID: fmt.Sprintf("tie-%d", i),
			SentAt: testfixture.BaseTime + 10_000, Kind: "text", Text: "tie"})
	}
	if err := w.UpsertMessages(recs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	r := openReader(t, f, nil)
	scope := allowedScope(t, f)
	total := f.AllowedTotal + 12

	seen := map[int64]bool{}
	var prevOldest store.Cursor
	cursor := store.Cursor{}
	pages := 0
	for {
		page, err := r.ReadPage(scope, cursor, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		pages++
		for i, m := range page {
			if seen[m.ID] {
				t.Fatalf("row %d repeated across pages", m.ID)
			}
			seen[m.ID] = true
			if i > 0 && !isBefore(page[i-1].SentAt, page[i-1].ID, m.SentAt, m.ID) {
				t.Fatalf("page not oldest first at index %d", i)
			}
		}
		oldest := page[0]
		if pages > 1 && !isBefore(oldest.SentAt, oldest.ID, prevOldest.SentAt, prevOldest.ID) {
			t.Fatal("pages do not move backwards in time")
		}
		prevOldest = store.Cursor{SentAt: oldest.SentAt, ID: oldest.ID}
		cursor = prevOldest
	}
	if len(seen) != total {
		t.Fatalf("saw %d rows, want %d", len(seen), total)
	}
}

func TestReadPageReturnsNewestRowsFirstBatch(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	page, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 2)
	if err != nil || len(page) != 2 {
		t.Fatalf("%d rows, %v", len(page), err)
	}
	if page[0].SentAt != testfixture.BaseTime+3000 || page[1].SentAt != testfixture.BaseTime+4000 {
		t.Fatalf("got times %d, %d", page[0].SentAt, page[1].SentAt)
	}
}

func TestReadPageNeverReturnsOtherChats(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	page, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range page {
		if m.ChatJID != testfixture.AllowedJID {
			t.Fatalf("row from chat %q leaked", m.ChatJID)
		}
	}
}

func TestSearchEscapesLikeWildcards(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	err = w.UpsertMessages([]store.Record{
		{ChatJID: testfixture.AllowedJID, SourceID: "w1", SentAt: testfixture.BaseTime + 20_000, Kind: "text", Text: "sale 50%_off today"},
		{ChatJID: testfixture.AllowedJID, SourceID: "w2", SentAt: testfixture.BaseTime + 21_000, Kind: "text", Text: "sale 500xoff today"},
		{ChatJID: testfixture.AllowedJID, SourceID: "w3", SentAt: testfixture.BaseTime + 22_000, Kind: "text", Text: `path a\b`},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	r := openReader(t, f, nil)
	scopes := allScopes(t, f)
	hits, err := r.Search(scopes, "50%_off", store.Cursor{}, 10)
	if err != nil || len(hits) != 1 || hits[0].Text != "sale 50%_off today" {
		t.Fatalf("wildcards not literal: %d hits, %v", len(hits), err)
	}
	hits, err = r.Search(scopes, `a\b`, store.Cursor{}, 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("backslash search: %d hits, %v", len(hits), err)
	}
	hits, err = r.Search(scopes, "%", store.Cursor{}, 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("lone percent matched %d rows, want 1", len(hits))
	}
}

func TestSearchOnlyWithinScopes(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	hits, err := r.Search(allScopes(t, f), testfixture.SearchWord, store.Cursor{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ChatJID != testfixture.AllowedJID {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestSearchIsNewestFirst(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	hits, err := r.Search(allScopes(t, f), "allowed", store.Cursor{}, 10)
	if err != nil || len(hits) < 2 {
		t.Fatalf("%d hits, %v", len(hits), err)
	}
	for i := 1; i < len(hits); i++ {
		if hits[i-1].SentAt < hits[i].SentAt {
			t.Fatal("search results are not newest first")
		}
	}
}

func TestChatSummariesOnlyListScopedChats(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	sums, err := r.ChatSummaries(allScopes(t, f))
	if err != nil || len(sums) != 1 || sums[0].JID != testfixture.AllowedJID || sums[0].Name != testfixture.AllowedLabel {
		t.Fatalf("summaries = %+v, %v", sums, err)
	}
	if sums[0].MessageCount != f.AllowedTotal {
		t.Fatalf("message count = %d, want %d", sums[0].MessageCount, f.AllowedTotal)
	}
}

func TestMediaInfoSameAnswerForMissingAndHidden(t *testing.T) {
	f := testfixture.New(t, nil)
	r := openReader(t, f, nil)
	scopes := allScopes(t, f)

	_, errMissing := r.MediaInfo(scopes, 987654)
	_, errHidden := r.MediaInfo(scopes, f.HiddenMedia)
	if !errors.Is(errMissing, store.ErrMediaNotAvailable) || errMissing != errHidden {
		t.Fatalf("missing: %v, hidden: %v", errMissing, errHidden)
	}
	info, err := r.MediaInfo(scopes, f.AllowedMedia)
	if err != nil || info.FileName != "photo-1.jpg" || info.Kind != "image" || info.ChatJID != testfixture.AllowedJID {
		t.Fatalf("allowed media = %+v, %v", info, err)
	}
}

func TestWriterUpsertsOnChatAndSourceID(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := w.MessageID(testfixture.AllowedJID, "allowed-0")
	err = w.UpsertMessages([]store.Record{{ChatJID: testfixture.AllowedJID, SourceID: "allowed-0",
		SentAt: testfixture.BaseTime, Kind: "text", Text: "edited text", Edited: true}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := w.MessageID(testfixture.AllowedJID, "allowed-0")
	_ = w.Close()
	if before != after {
		t.Fatalf("row id changed from %d to %d on upsert", before, after)
	}
	r := openReader(t, f, nil)
	page, _ := r.ReadPage(allowedScope(t, f), store.Cursor{}, 200)
	if len(page) != 5 {
		t.Fatalf("upsert created a duplicate: %d rows", len(page))
	}
	var found bool
	for _, m := range page {
		if m.ID == after {
			found = m.Text == "edited text" && m.Edited
		}
	}
	if !found {
		t.Fatal("upsert did not update the row")
	}
}

func TestWriterBatchesLargeInput(t *testing.T) {
	f := testfixture.New(t, nil)
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var recs []store.Record
	for i := 0; i < 1234; i++ {
		recs = append(recs, store.Record{ChatJID: testfixture.AllowedJID, SourceID: fmt.Sprintf("bulk-%d", i),
			SentAt: testfixture.BaseTime + 100_000 + int64(i), Kind: "text", Text: "bulk"})
	}
	if err := w.UpsertMessages(recs); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	r := openReader(t, f, nil)
	hits, err := r.Search(allScopes(t, f), "bulk", store.Cursor{}, 200)
	if err != nil || len(hits) != 200 {
		t.Fatalf("%d hits, %v", len(hits), err)
	}
}

func TestLogsCarryNoMessageText(t *testing.T) {
	const canary = "CANARY-7f3a-secret-body"
	var buf bytes.Buffer
	log := logx.New(&buf)
	f := testfixture.New(t, log)

	w, err := store.OpenWriter(f.Dir.MessagesDB(), log)
	if err != nil {
		t.Fatal(err)
	}
	err = w.UpsertMessages([]store.Record{{ChatJID: testfixture.AllowedJID, SourceID: "canary",
		SentAt: testfixture.BaseTime + 50_000, Kind: "text", Text: canary, SenderName: canary}})
	if err != nil {
		t.Fatal(err)
	}
	// A failing write: the chat kind violates the schema check.
	_ = w.UpsertChat(store.Chat{JID: canary + "@g.us", Name: canary, Kind: canary})
	_ = w.Close()

	r, err := store.OpenReader(f.Dir.MessagesDB(), log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Search(allScopes(t, f), canary, store.Cursor{}, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 5); err != nil {
		t.Fatal(err)
	}
	_, _ = f.Gate.Scope(canary + "@g.us")
	_ = r.Close()
	if _, err := r.ReadPage(allowedScope(t, f), store.Cursor{}, 5); !errors.Is(err, store.ErrStoreQuery) {
		t.Fatalf("closed reader err = %v", err)
	}

	out := buf.String()
	if out == "" {
		t.Fatal("expected log output")
	}
	for _, banned := range []string{canary, testfixture.HiddenJID, testfixture.AllowedJID, "Sender One", "allowed message"} {
		if strings.Contains(out, banned) {
			t.Fatalf("log output contains %q", banned)
		}
	}
}

// isBefore reports whether (sentAt, id) sorts strictly before (otherSentAt, otherID).
func isBefore(sentAt, id, otherSentAt, otherID int64) bool {
	return sentAt < otherSentAt || (sentAt == otherSentAt && id < otherID)
}
