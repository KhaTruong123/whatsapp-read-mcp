package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

func TestReadMessagesLimits(t *testing.T) {
	e := newEnv(t)
	addMessages(t, e.f, 600, 20)
	chat := map[string]any{"chat": testfixture.AllowedJID}
	with := func(limit any) map[string]any { return map[string]any{"chat": testfixture.AllowedJID, "limit": limit} }

	if out := decode[readOut](t, e.call("read_messages", chat)); out.Returned != 50 || !out.HasMore {
		t.Fatalf("default returned %d has_more %v", out.Returned, out.HasMore)
	}
	if out := decode[readOut](t, e.call("read_messages", with(1))); out.Returned != 1 || !out.HasMore || out.NextCursor == "" {
		t.Fatalf("limit 1 returned %d", out.Returned)
	}
	if out := decode[readOut](t, e.call("read_messages", with(500))); out.Returned < 100 || out.Returned > 500 || !out.HasMore {
		t.Fatalf("limit 500 returned %d (the size cap may shrink it)", out.Returned)
	}
	for _, bad := range []any{0, 501, -1} {
		if res := e.call("read_messages", with(bad)); !res.IsError {
			t.Errorf("limit %v accepted", bad)
		}
	}
	if res := e.call("read_messages", map[string]any{"chat": ""}); !res.IsError {
		t.Error("empty chat accepted")
	}
	if res := e.call("read_messages", map[string]any{"chat": strings.Repeat("a", 201)}); !res.IsError {
		t.Error("201-character chat accepted")
	}
	if res := e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "extra": 1}); !res.IsError {
		t.Error("unknown property accepted")
	}
}

func TestPagingCoversAllMessagesOnce(t *testing.T) {
	e := newEnv(t)
	addMessages(t, e.f, 120, 20)
	seen := map[int64]bool{}
	var order []int64
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		args := map[string]any{"chat": testfixture.AllowedJID, "limit": 50}
		if cursor != "" {
			args["before_cursor"] = cursor
		}
		out := decode[readOut](t, e.call("read_messages", args))
		for i := len(out.Messages) - 1; i >= 0; i-- {
			id := out.Messages[i].MessageID
			if seen[id] {
				t.Fatalf("message %d returned twice", id)
			}
			seen[id] = true
			order = append(order, id)
		}
		if !out.HasMore {
			if out.NextCursor != "" {
				t.Fatal("next_cursor set on the last page")
			}
			break
		}
		cursor = out.NextCursor
	}
	if len(seen) != 125 {
		t.Fatalf("paging covered %d messages, want 125", len(seen))
	}
	for i := 1; i < len(order); i++ {
		if order[i] >= order[i-1] {
			t.Fatalf("pages not strictly older: %d after %d", order[i], order[i-1])
		}
	}
}

func TestCursorFromOtherChatRejected(t *testing.T) {
	e := newEnv(t)
	allowBoth(t, e.f)
	first := decode[readOut](t, e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "limit": 2}))
	res := e.call("read_messages", map[string]any{"chat": testfixture.HiddenJID, "before_cursor": first.NextCursor})
	if !res.IsError || text(t, res) != badCursor {
		t.Fatalf("cross-chat cursor result = %q", text(t, res))
	}
	for _, junk := range []string{"not-base64!!", "e30", strings.Repeat("A", 600)} {
		res := e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "before_cursor": junk})
		if !res.IsError || text(t, res) != badCursor {
			t.Errorf("junk cursor %.10q result = %q", junk, text(t, res))
		}
	}
}

func TestResponseCapShrinksPage(t *testing.T) {
	e := newEnv(t)
	addMessages(t, e.f, 500, 3000)
	res := e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "limit": 500})
	body := text(t, res)
	out := decode[readOut](t, res)
	if n := len([]rune(body)); n > 50_000 {
		t.Fatalf("text block has %d characters", n)
	}
	if out.Returned >= 500 || out.Returned < 5 || !out.HasMore || out.NextCursor == "" || out.Returned != len(out.Messages) {
		t.Fatalf("returned %d has_more %v cursor %q", out.Returned, out.HasMore, out.NextCursor)
	}
	if !strings.Contains(body, "of 500 asked") {
		t.Fatalf("header does not say how many were returned of how many asked:\n%.300s", body)
	}
	if got := strings.Count(body, "</whatsapp_message_untrusted>"); got != out.Returned {
		t.Fatalf("text block has %d messages, structured has %d", got, out.Returned)
	}
	next := decode[readOut](t, e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "limit": 5, "before_cursor": out.NextCursor}))
	if len(next.Messages) == 0 || next.Messages[len(next.Messages)-1].MessageID >= out.Messages[0].MessageID {
		t.Fatalf("next page does not continue before the oldest kept message")
	}
	if next.Messages[len(next.Messages)-1].MessageID != out.Messages[0].MessageID-1 {
		t.Fatalf("gap between pages: next newest %d, oldest kept %d", next.Messages[len(next.Messages)-1].MessageID, out.Messages[0].MessageID)
	}
}

func TestLongMessageIsCutInBothOutputs(t *testing.T) {
	e := newEnv(t)
	addMessages(t, e.f, 1, 9000)
	res := e.call("read_messages", map[string]any{"chat": testfixture.AllowedJID, "limit": 1})
	out := decode[readOut](t, res)
	if !strings.Contains(out.Messages[0].UntrustedText, "[truncated: ") || !strings.Contains(text(t, res), "[truncated: ") {
		t.Fatal("long message not cut")
	}
}

func TestSearchNeverReturnsHiddenChats(t *testing.T) {
	e := newEnv(t)
	out := decode[searchOut](t, e.call("search_messages", map[string]any{"query": "needle"}))
	if len(out.Results) != 1 || out.Results[0].Chat != testfixture.AllowedJID || out.Results[0].Label != testfixture.AllowedLabel {
		t.Fatalf("results = %+v", out.Results)
	}
	hiddenOnly := decode[searchOut](t, e.call("search_messages", map[string]any{"query": "hidden message"}))
	if len(hiddenOnly.Results) != 0 || hiddenOnly.HasMore || hiddenOnly.NextCursor != "" {
		t.Fatalf("hidden-only query returned %+v", hiddenOnly)
	}
}

func TestSearchLimitsAndPaging(t *testing.T) {
	e := newEnv(t)
	addMessages(t, e.f, 130, 20)
	for _, bad := range []map[string]any{{"query": "a"}, {"query": strings.Repeat("a", 201)}, {"query": "bulk", "limit": 0}, {"query": "bulk", "limit": 101}} {
		if res := e.call("search_messages", bad); !res.IsError {
			t.Errorf("accepted %v", bad)
		}
	}
	if out := decode[searchOut](t, e.call("search_messages", map[string]any{"query": "bulk"})); len(out.Results) != 20 || !out.HasMore {
		t.Fatalf("default search returned %d", len(out.Results))
	}
	seen := map[int64]bool{}
	cursor := ""
	for i := 0; i < 5; i++ {
		args := map[string]any{"query": "bulk", "limit": 100, "chat": testfixture.AllowedLabel}
		if cursor != "" {
			args["before_cursor"] = cursor
		}
		out := decode[searchOut](t, e.call("search_messages", args))
		for _, r := range out.Results {
			if seen[r.MessageID] {
				t.Fatalf("hit %d twice", r.MessageID)
			}
			seen[r.MessageID] = true
		}
		if !out.HasMore {
			break
		}
		cursor = out.NextCursor
	}
	if len(seen) != 130 {
		t.Fatalf("search paging covered %d, want 130", len(seen))
	}
}
