// Package access is the one place the allowlist is enforced. Store readers
// accept only the scope types built here.
package access

import (
	"errors"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
)

var (
	// ErrChatNotAvailable is the single answer for a chat that is not allowed,
	// does not exist, or is ambiguous. The gate never looks at messages.db, so
	// it cannot reveal which of those it is.
	ErrChatNotAvailable = errors.New("chat not available")
	// ErrAllowlistUnreadable means the allowlist file cannot be trusted; every chat is refused.
	ErrAllowlistUnreadable = allowlist.ErrUnreadable
)

// ChatScope is permission to read exactly one allowlisted chat.
type ChatScope struct{ jid string }

// JID returns the chat the scope covers.
func (s ChatScope) JID() string { return s.jid }

// AsSet turns the permission for one chat into a set of exactly that chat.
// It grants nothing the scope did not already grant.
func (s ChatScope) AsSet() ScopeSet { return ScopeSet{jids: []string{s.jid}} }

// ScopeSet is permission to read every allowlisted chat.
type ScopeSet struct{ jids []string }

// JIDs returns a copy of the allowed chat ids.
func (s ScopeSet) JIDs() []string { return append([]string(nil), s.jids...) }

// Gate turns a chat reference into a scope.
type Gate struct {
	path string
	log  *logx.Logger
}

// NewGate reads the allowlist at path on every call. log may be nil.
func NewGate(path string, log *logx.Logger) *Gate { return &Gate{path: path, log: log} }

func (g *Gate) load() (allowlist.List, error) {
	l, err := allowlist.Load(g.path)
	if err != nil {
		g.log.Event(logx.EventAllowlistError, logx.Code(logx.CodeAllowlistUnreadable))
		return allowlist.List{}, ErrAllowlistUnreadable
	}
	return l, nil
}

// Scope resolves a JID or an exact, case-insensitive label.
func (g *Gate) Scope(chatRef string) (ChatScope, error) {
	l, err := g.load()
	if err != nil {
		return ChatScope{}, err
	}
	for _, e := range l.Chats {
		if e.JID == chatRef {
			g.log.Event(logx.EventGateScope, logx.Count(logx.KeyScopes, 1))
			return ChatScope{jid: e.JID}, nil
		}
	}
	var match string
	matches := 0
	for _, e := range l.Chats {
		if chatRef != "" && strings.EqualFold(e.Label, chatRef) {
			match = e.JID
			matches++
		}
	}
	if matches == 1 {
		g.log.Event(logx.EventGateScope, logx.Count(logx.KeyScopes, 1))
		return ChatScope{jid: match}, nil
	}
	g.log.Event(logx.EventGateRefused, logx.Code(logx.CodeChatNotAvailable))
	return ChatScope{}, ErrChatNotAvailable
}

// AllScopes returns every allowlisted chat. An empty list is not an error.
func (g *Gate) AllScopes() (ScopeSet, error) {
	l, err := g.load()
	if err != nil {
		return ScopeSet{}, err
	}
	set := ScopeSet{}
	for _, e := range l.Chats {
		set.jids = append(set.jids, e.JID)
	}
	g.log.Event(logx.EventGateScope, logx.Count(logx.KeyScopes, len(set.jids)))
	return set, nil
}
