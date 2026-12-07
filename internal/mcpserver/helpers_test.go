package mcpserver_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/mcpserver"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	notAvailable  = "Chat not available. Only chats on the user's allowlist can be read. Call list_allowed_chats to see them."
	msgNotAvail   = "Message not available. Only messages in allowlisted chats can be read."
	badCursor     = "before_cursor is not valid for this chat. Call again without it."
	noDataYet     = `No WhatsApp data yet. Ask the user to run "wa-desktop-sync status" in Terminal.`
	allowlistBad  = `The allowlist cannot be read safely, so no chat is readable. Ask the user to run "wa-desktop-sync allow list" in Terminal.`
	queueFullText = "Too many media requests are waiting. Try again in a minute."
)

type env struct {
	t   *testing.T
	f   *testfixture.Fixture
	srv *mcpserver.Server
	cs  *mcp.ClientSession
}

func newEnv(t *testing.T) *env {
	t.Helper()
	f := testfixture.New(t, nil)
	return connect(t, f, f.Dir)
}

func connect(t *testing.T, f *testfixture.Fixture, dir datadir.Dir) *env {
	t.Helper()
	srv := mcpserver.New(dir, nil)
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close(); _ = srv.Close() })
	return &env{t: t, f: f, srv: srv, cs: cs}
}

func (e *env) call(tool string, args map[string]any) *mcp.CallToolResult {
	e.t.Helper()
	res, err := e.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		e.t.Fatalf("%s: protocol error: %v", tool, err)
	}
	return res
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var b strings.Builder
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			t.Fatalf("unexpected content type %T", c)
		}
		b.WriteString(tc.Text)
	}
	return b.String()
}

func decode[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool returned an error: %s", text(t, res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content: %v", err)
	}
	return out
}

type msgOut struct {
	MessageID         int64  `json:"message_id"`
	SentAt            string `json:"sent_at"`
	Sender            string `json:"sender"`
	SenderNumber      string `json:"sender_number"`
	FromMe            bool   `json:"from_me"`
	Kind              string `json:"kind"`
	UntrustedText     string `json:"untrusted_text"`
	UntrustedFileName string `json:"untrusted_file_name"`
	HasMedia          bool   `json:"has_media"`
	Edited            bool   `json:"edited"`
	Deleted           bool   `json:"deleted"`
}

type readOut struct {
	Chat       string   `json:"chat"`
	Label      string   `json:"label"`
	Messages   []msgOut `json:"messages"`
	Returned   int      `json:"returned"`
	HasMore    bool     `json:"has_more"`
	NextCursor string   `json:"next_cursor"`
}

type searchHit struct {
	msgOut
	Chat  string `json:"chat"`
	Label string `json:"label"`
}

type searchOut struct {
	Results    []searchHit `json:"results"`
	HasMore    bool        `json:"has_more"`
	NextCursor string      `json:"next_cursor"`
}

type chatsOut struct {
	Chats []struct {
		Chat          string `json:"chat"`
		Label         string `json:"label"`
		Kind          string `json:"kind"`
		LastMessageAt string `json:"last_message_at"`
		MessageCount  int    `json:"message_count"`
	} `json:"chats"`
}

type mediaOut struct {
	Status            string `json:"status"`
	UntrustedFileName string `json:"untrusted_file_name"`
	Mime              string `json:"mime"`
	SizeBytes         int64  `json:"size_bytes"`
	Path              string `json:"path"`
}

// addMessages appends n synthetic text messages to the allowed chat, after the fixture's own.
func addMessages(t *testing.T, f *testfixture.Fixture, n, textLen int) {
	t.Helper()
	w, err := store.OpenWriter(f.Dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	recs := make([]store.Record, 0, n)
	for i := 0; i < n; i++ {
		body := fmt.Sprintf("bulk %04d ", i)
		if textLen > len(body) {
			body += strings.Repeat("x", textLen-len(body))
		}
		recs = append(recs, store.Record{
			ChatJID: testfixture.AllowedJID, SourceID: fmt.Sprintf("bulk-%d", i),
			SenderJID: "200000000001@s.whatsapp.net", SenderName: "Sender One",
			SentAt: testfixture.BaseTime + 10_000 + int64(i)*1000, Kind: "text", Text: body,
		})
	}
	if err := w.UpsertMessages(recs); err != nil {
		t.Fatal(err)
	}
}

// allowBoth puts the hidden fixture chat on the allowlist as well.
func allowBoth(t *testing.T, f *testfixture.Fixture) {
	t.Helper()
	l := allowlist.List{Version: 1, Chats: []allowlist.Entry{
		{JID: testfixture.AllowedJID, Label: testfixture.AllowedLabel},
		{JID: testfixture.HiddenJID, Label: testfixture.HiddenLabel},
	}}
	if err := allowlist.Save(f.Dir.AllowlistFile(), l); err != nil {
		t.Fatal(err)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

// messageID looks up the store id of a seeded allowed-chat message by source id.
func messageID(t *testing.T, e *env, sourceID string) (int64, error) {
	t.Helper()
	w, err := store.OpenWriter(e.f.Dir.MessagesDB(), nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = w.Close() }()
	return w.MessageID(testfixture.AllowedJID, sourceID)
}
