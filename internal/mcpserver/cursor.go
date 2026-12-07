package mcpserver

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// A cursor marks a position, nothing more. It is not authorization: the gate
// checks the chat on every call, and a forged cursor can only move inside a
// chat the caller may already read.
type cursorPayload struct {
	Scope  string `json:"c"`
	SentAt int64  `json:"t"`
	ID     int64  `json:"i"`
}

// scopeTag binds a cursor to one chat (or to "all chats" for a search).
func scopeTag(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:4])
}

func encodeCursor(tag string, c store.Cursor) string {
	raw, _ := json.Marshal(cursorPayload{Scope: tag, SentAt: c.SentAt, ID: c.ID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor returns the zero cursor for an empty string.
func decodeCursor(s, tag string) (store.Cursor, error) {
	if s == "" {
		return store.Cursor{}, nil
	}
	if len(s) > maxCursorChars {
		return store.Cursor{}, errBadCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return store.Cursor{}, errBadCursor
	}
	var p cursorPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Scope != tag || p.SentAt <= 0 || p.ID <= 0 {
		return store.Cursor{}, errBadCursor
	}
	return store.Cursor{SentAt: p.SentAt, ID: p.ID}, nil
}
