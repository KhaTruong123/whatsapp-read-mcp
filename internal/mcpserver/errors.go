package mcpserver

import (
	"errors"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Fixed refusal texts. They never carry a path, a driver message or a chat id.
const (
	msgChatNotAvailable    = "Chat not available. Only chats on the user's allowlist can be read. Call list_allowed_chats to see them."
	msgMessageNotAvailable = "Message not available. Only messages in allowlisted chats can be read."
	msgAllowlistUnreadable = `The allowlist cannot be read safely, so no chat is readable. Ask the user to run "wa-desktop-sync allow list" in Terminal.`
	msgBadCursor           = "before_cursor is not valid for this chat. Call again without it."
	msgNoData              = `No WhatsApp data yet. Ask the user to run "wa-desktop-sync status" in Terminal.`
	msgQueueFull           = "Too many media requests are waiting. Try again in a minute."
	msgStoreUnreadable     = "WhatsApp data could not be read right now. Try again in a minute."
	msgBadArguments        = "The arguments are not valid for this tool. Check the tool description."
)

var (
	errNoData    = errors.New("no data yet")
	errBadCursor = errors.New("bad cursor")
)

// refusal builds an error result. The typed output stays zero.
func refusal[Out any](msg string) (*mcp.CallToolResult, Out, error) {
	var zero Out
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, zero, nil
}

// refuseFor maps an internal error to its fixed text.
func refuseFor[Out any](err error, notAvailable string) (*mcp.CallToolResult, Out, error) {
	switch {
	case errors.Is(err, access.ErrAllowlistUnreadable):
		return refusal[Out](msgAllowlistUnreadable)
	case errors.Is(err, access.ErrChatNotAvailable):
		return refusal[Out](msgChatNotAvailable)
	case errors.Is(err, store.ErrMediaNotAvailable):
		return refusal[Out](msgMessageNotAvailable)
	case errors.Is(err, errNoData):
		return refusal[Out](msgNoData)
	case errors.Is(err, errBadCursor):
		return refusal[Out](msgBadCursor)
	case errors.Is(err, store.ErrQueueFull):
		return refusal[Out](msgQueueFull)
	case notAvailable != "":
		return refusal[Out](notAvailable)
	}
	return refusal[Out](msgStoreUnreadable)
}
