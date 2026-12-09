package desktopdb

import (
	"sort"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// SearchChats finds chats in the Desktop database by name, so a chat can be
// allowed before anything of it is stored. It opens the source read-only in
// place, with the same rules as a sync run, and writes nothing. The result is
// every chat whose name contains all the words (case-insensitive), newest
// activity first, at most limit rows.
func SearchChats(sourcePath, words string, limit int) ([]store.CatalogEntry, error) {
	terms := strings.Fields(strings.ToLower(words))
	if len(terms) == 0 {
		return nil, nil
	}
	src, err := openSource(sourcePath)
	if err != nil {
		return nil, err
	}
	defer src.close()
	chats, err := src.chats()
	if err != nil {
		return nil, err
	}
	var out []store.CatalogEntry
	for _, c := range chats {
		lower := strings.ToLower(c.name)
		match := true
		for _, t := range terms {
			if !strings.Contains(lower, t) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		last := int64(0)
		if c.lastMessage.Valid {
			last = CoreDataToUnixMilli(c.lastMessage.Float64)
		}
		out = append(out, store.CatalogEntry{JID: c.jid, Name: c.name, Kind: chatKind(c.jid), LastMessageAt: last})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastMessageAt > out[j].LastMessageAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// StateOf maps an error from SearchChats or Run to the state code it stands
// for, for example no_full_disk_access.
func StateOf(err error) string { return stateOf(err) }
