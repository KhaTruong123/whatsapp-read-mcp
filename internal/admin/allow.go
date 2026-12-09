package admin

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/render"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// MaxMatches is how many search results are shown.
const MaxMatches = 20

// FindError says why the chat search could not read WhatsApp Desktop's
// database. State is a code such as no_full_disk_access, never text from the
// database.
type FindError struct{ State string }

func (e *FindError) Error() string { return "chat search failed: " + e.State }

// AllowDeps are the inputs of the allow subcommands.
type AllowDeps struct {
	IO            IO
	AllowlistPath string
	// FindChats searches chat names in WhatsApp Desktop's own database at the
	// moment of the call, newest activity first. Nothing is stored.
	FindChats func(words string, limit int) ([]store.CatalogEntry, error)
	Now       func() time.Time
	Zone      *time.Location
}

func (d AllowDeps) zone() *time.Location {
	if d.Zone != nil {
		return d.Zone
	}
	return time.Local
}

func formatDate(ms int64, zone *time.Location) string {
	if ms <= 0 {
		return "no messages"
	}
	return time.UnixMilli(ms).In(zone).Format("2006-01-02")
}

// parsePick turns an answer into an index into a list of n items.
func parsePick(answer string, n int) (int, bool) {
	i, err := strconv.Atoi(answer)
	if err != nil || i < 1 || i > n {
		return 0, false
	}
	return i - 1, true
}

func matchesAll(name string, terms []string) bool {
	lower := strings.ToLower(name)
	for _, t := range terms {
		if !strings.Contains(lower, t) {
			return false
		}
	}
	return true
}

// AllowAdd searches chat names in WhatsApp Desktop, lets the person pick one, and saves it after a typed ALLOW.
func AllowAdd(d AllowDeps, words string) int {
	out := d.IO.Out
	if !d.IO.requireTerminal() {
		return ExitNoTerminal
	}
	if strings.TrimSpace(words) == "" {
		say(out, "Give at least one word of the chat name.")
		return ExitFailed
	}
	list, err := allowlist.Load(d.AllowlistPath)
	if err != nil {
		say(out, "The allowlist file cannot be read. Nothing was changed.")
		return ExitFailed
	}
	matches, err := d.FindChats(words, MaxMatches)
	if err != nil {
		var fe *FindError
		if errors.As(err, &fe) {
			sayf(out, "WhatsApp Desktop's database cannot be read (%s). Nothing was changed.\n", fe.State)
		} else {
			say(out, "The chat search failed. Nothing was changed.")
		}
		return ExitFailed
	}
	if len(matches) == 0 {
		say(out, "No chat name matches.")
		return ExitFailed
	}
	zone := d.zone()
	for i, m := range matches {
		sayf(out, "%2d. %s (%s, last message %s)\n", i+1, render.VisibleLine(m.Name), m.Kind, formatDate(m.LastMessageAt, zone))
	}
	p := newPrompter(d.IO)
	answer, _ := p.ask("Type the number of the chat to allow (anything else cancels): ")
	idx, ok := parsePick(answer, len(matches))
	if !ok {
		say(out, "Cancelled. Nothing was changed.")
		return ExitAborted
	}
	chosen := matches[idx]
	for _, e := range list.Chats {
		if e.JID == chosen.JID {
			say(out, "This chat is already allowed.")
			return ExitOK
		}
	}
	sayf(out, "Claude will be able to read every message in %q (%s).\n", render.VisibleLine(chosen.Name), render.VisibleLine(chosen.JID))
	if !p.confirm(WordAllow) {
		say(out, "Cancelled. Nothing was changed.")
		return ExitAborted
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	list.Chats = append(list.Chats, allowlist.Entry{JID: chosen.JID, Label: chosen.Name, AddedAt: now().Format(time.RFC3339)})
	if err := allowlist.Save(d.AllowlistPath, list); err != nil {
		say(out, "The allowlist could not be saved.")
		return ExitFailed
	}
	sayf(out, "Allowed. The allowlist now has %d chat(s).\n", len(list.Chats))
	return ExitOK
}

// AllowRemove lists allowlist entries that match the words and removes one after a typed ALLOW.
func AllowRemove(d AllowDeps, words string) int {
	out := d.IO.Out
	if !d.IO.requireTerminal() {
		return ExitNoTerminal
	}
	terms := strings.Fields(strings.ToLower(words))
	if len(terms) == 0 {
		say(out, "Give at least one word of the chat name.")
		return ExitFailed
	}
	list, err := allowlist.Load(d.AllowlistPath)
	if err != nil {
		say(out, "The allowlist file cannot be read. Nothing was changed.")
		return ExitFailed
	}
	var idxs []int
	for i, e := range list.Chats {
		if matchesAll(e.Label, terms) {
			idxs = append(idxs, i)
		}
	}
	if len(idxs) == 0 {
		say(out, "No allowed chat matches.")
		return ExitFailed
	}
	for n, i := range idxs {
		sayf(out, "%2d. %s\n", n+1, render.VisibleLine(list.Chats[i].Label))
	}
	p := newPrompter(d.IO)
	answer, _ := p.ask("Type the number of the chat to remove (anything else cancels): ")
	pick, ok := parsePick(answer, len(idxs))
	if !ok {
		say(out, "Cancelled. Nothing was changed.")
		return ExitAborted
	}
	at := idxs[pick]
	chosen := list.Chats[at]
	sayf(out, "Claude will no longer be able to read %q (%s).\n", render.VisibleLine(chosen.Label), render.VisibleLine(chosen.JID))
	if !p.confirm(WordAllow) {
		say(out, "Cancelled. Nothing was changed.")
		return ExitAborted
	}
	list.Chats = append(list.Chats[:at], list.Chats[at+1:]...)
	if err := allowlist.Save(d.AllowlistPath, list); err != nil {
		say(out, "The allowlist could not be saved.")
		return ExitFailed
	}
	sayf(out, "Removed. The allowlist now has %d chat(s).\n", len(list.Chats))
	return ExitOK
}

// AllowList prints label, JID and added date. It needs no terminal: it shows
// nothing that the list_allowed_chats tool does not show.
func AllowList(d AllowDeps) int {
	out := d.IO.Out
	list, err := allowlist.Load(d.AllowlistPath)
	if err != nil {
		if errors.Is(err, allowlist.ErrUnreadable) {
			say(out, "The allowlist file cannot be read.")
		}
		return ExitFailed
	}
	if len(list.Chats) == 0 {
		say(out, "No chat is allowed.")
		return ExitOK
	}
	for _, e := range list.Chats {
		sayf(out, "%s\t%s\t%s\n", render.VisibleLine(e.Label), render.VisibleLine(e.JID), render.VisibleLine(e.AddedAt))
	}
	return ExitOK
}
