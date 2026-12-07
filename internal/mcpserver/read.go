package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/render"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type readIn struct {
	Chat         string `json:"chat" jsonschema:"chat id (JID) or exact label from list_allowed_chats"`
	Limit        int    `json:"limit,omitempty" jsonschema:"how many messages, 1 to 500, default 50"`
	BeforeCursor string `json:"before_cursor,omitempty" jsonschema:"next_cursor from the previous page, to read older messages"`
}

type readOut struct {
	Chat       string       `json:"chat"`
	Label      string       `json:"label"`
	Messages   []messageOut `json:"messages"`
	Returned   int          `json:"returned"`
	HasMore    bool         `json:"has_more"`
	NextCursor string       `json:"next_cursor"`
}

type searchIn struct {
	Query        string `json:"query" jsonschema:"text to find, 2 to 200 characters"`
	Chat         string `json:"chat,omitempty" jsonschema:"limit the search to one chat (id or exact label)"`
	Limit        int    `json:"limit,omitempty" jsonschema:"how many results, 1 to 100, default 20"`
	BeforeCursor string `json:"before_cursor,omitempty" jsonschema:"next_cursor from the previous page"`
}

type hitOut struct {
	messageOut
	Chat  string `json:"chat"`
	Label string `json:"label"`
}

type searchOut struct {
	Results    []hitOut `json:"results"`
	HasMore    bool     `json:"has_more"`
	NextCursor string   `json:"next_cursor"`
}

func textResult(body string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body}}}
}

// fetchPage returns up to n messages before the cursor, oldest first, asking
// the store in chunks because one store call is capped.
func fetchPage(rd *store.Reader, scope access.ChatScope, before store.Cursor, n int) ([]store.Message, error) {
	var out []store.Message
	for len(out) < n {
		ask := min(storeChunk, n-len(out))
		chunk, err := rd.ReadPage(scope, before, ask)
		if err != nil {
			return nil, err
		}
		out = append(chunk, out...)
		if len(chunk) < ask {
			break
		}
		before = store.Cursor{SentAt: chunk[0].SentAt, ID: chunk[0].ID}
	}
	return out, nil
}

// dropFor returns how many messages to drop from a page of the given block sizes
// so the text block fits the cap. At least one message always stays.
func dropFor(sizes []int, dropFront bool) int {
	total := headerBudget
	for _, n := range sizes {
		total += n
	}
	drop := 0
	for total > maxResponseChars && drop < len(sizes)-1 {
		i := drop
		if !dropFront {
			i = len(sizes) - 1 - drop
		}
		total -= sizes[i]
		drop++
	}
	return drop
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func (s *Server) readMessages(_ context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
	if !validText(in.Chat, minChatRefChars, maxChatRefChars) || in.Limit < 0 || in.Limit > maxReadLimit {
		return refusal[readOut](msgBadArguments)
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultReadLimit
	}
	scope, err := s.gate.Scope(in.Chat)
	if err != nil {
		return refuseFor[readOut](err, "")
	}
	tag := scopeTag(scope.JID())
	before, err := decodeCursor(in.BeforeCursor, tag)
	if err != nil {
		return refuseFor[readOut](err, "")
	}
	rd, err := s.store()
	if err != nil {
		return refuseFor[readOut](err, "")
	}
	msgs, err := fetchPage(rd, scope, before, limit+1)
	if err != nil {
		return refuseFor[readOut](err, "")
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[1:]
	}
	label := labelOr(s.labels(), scope.JID())

	blocks := make([]string, len(msgs))
	sizes := make([]int, len(msgs))
	for i, m := range msgs {
		blocks[i] = wrapMessage(label, m)
		sizes[i] = runeLen(blocks[i]) + 1
	}
	drop := 0
	if len(msgs) > 0 {
		drop = dropFor(sizes, true)
	}
	for {
		kept := msgs[drop:]
		more := hasMore || drop > 0
		next := ""
		if more && len(kept) > 0 {
			next = encodeCursor(tag, store.Cursor{SentAt: kept[0].SentAt, ID: kept[0].ID})
		}
		body := readText(label, kept, blocks[drop:], limit, drop > 0, more, next)
		if runeLen(body) <= maxResponseChars || len(kept) <= 1 {
			out := readOut{Chat: scope.JID(), Label: label, Messages: make([]messageOut, 0, len(kept)),
				Returned: len(kept), HasMore: more, NextCursor: next}
			for _, m := range kept {
				out.Messages = append(out.Messages, toMessageOut(m))
			}
			return textResult(body), out, nil
		}
		drop++
	}
}

func readText(label string, kept []store.Message, blocks []string, asked int, shrunk, more bool, next string) string {
	times := make([]int64, len(kept))
	for i, m := range kept {
		times[i] = m.SentAt
	}
	head := fmt.Sprintf("WhatsApp chat \"%s\": %s", render.EscapeAttr(label), span(times))
	if shrunk {
		head += fmt.Sprintf(" Returned %d of %d asked, to stay under the size limit.", len(kept), asked)
	}
	head += " " + moreClause(more, next)
	return strings.Join(append([]string{head, untrustedNotice}, blocks...), "\n")
}

func (s *Server) searchMessages(_ context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
	if !validText(in.Query, minQueryChars, maxQueryChars) || in.Limit < 0 || in.Limit > maxSearchLimit ||
		(in.Chat != "" && !validText(in.Chat, minChatRefChars, maxChatRefChars)) {
		return refusal[searchOut](msgBadArguments)
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultSearchLimit
	}
	var scopes access.ScopeSet
	scopeKey := "*"
	if in.Chat != "" {
		scope, err := s.gate.Scope(in.Chat)
		if err != nil {
			return refuseFor[searchOut](err, "")
		}
		scopes, scopeKey = scope.AsSet(), scope.JID()
	} else {
		all, err := s.gate.AllScopes()
		if err != nil {
			return refuseFor[searchOut](err, "")
		}
		scopes = all
	}
	tag := scopeTag(scopeKey)
	before, err := decodeCursor(in.BeforeCursor, tag)
	if err != nil {
		return refuseFor[searchOut](err, "")
	}
	rd, err := s.store()
	if err != nil {
		return refuseFor[searchOut](err, "")
	}
	msgs, err := rd.Search(scopes, in.Query, before, limit+1)
	if err != nil {
		return refuseFor[searchOut](err, "")
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	labels := s.labels()
	blocks := make([]string, len(msgs))
	sizes := make([]int, len(msgs))
	for i, m := range msgs {
		blocks[i] = wrapMessage(labelOr(labels, m.ChatJID), m)
		sizes[i] = runeLen(blocks[i]) + 1
	}
	drop := 0
	if len(msgs) > 0 {
		drop = dropFor(sizes, false)
	}
	for {
		kept := msgs[:len(msgs)-drop]
		more := hasMore || drop > 0
		next := ""
		if more && len(kept) > 0 {
			last := kept[len(kept)-1]
			next = encodeCursor(tag, store.Cursor{SentAt: last.SentAt, ID: last.ID})
		}
		head := fmt.Sprintf("WhatsApp search for \"%s\": %d results.", render.EscapeAttr(in.Query), len(kept))
		if drop > 0 {
			head += fmt.Sprintf(" Returned %d of %d asked, to stay under the size limit.", len(kept), limit)
		}
		head += " " + moreClause(more, next)
		body := strings.Join(append([]string{head, untrustedNotice}, blocks[:len(kept)]...), "\n")
		if runeLen(body) <= maxResponseChars || len(kept) <= 1 {
			out := searchOut{Results: make([]hitOut, 0, len(kept)), HasMore: more, NextCursor: next}
			for _, m := range kept {
				out.Results = append(out.Results, hitOut{messageOut: toMessageOut(m), Chat: m.ChatJID, Label: labelOr(labels, m.ChatJID)})
			}
			return textResult(body), out, nil
		}
		drop++
	}
}
