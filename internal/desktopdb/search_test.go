package desktopdb_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
)

func TestSearchChatsFindsByNameWithoutWriting(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.chat(3, directJID, directName)
	src.close()
	before := dirListing(t, src.Container)
	got, err := desktopdb.SearchChats(src.Path, "HIDDEN family", 20)
	if err != nil || len(got) != 1 || got[0].JID != hiddenJID || got[0].Kind != "group" || got[0].LastMessageAt != now.Add(-24*time.Hour).UnixMilli() {
		t.Fatalf("search = %+v, %v", got, err)
	}
	if got, _ := desktopdb.SearchChats(src.Path, "zzz", 20); len(got) != 0 {
		t.Fatalf("unmatched search = %+v", got)
	}
	if got, _ := desktopdb.SearchChats(src.Path, "o", 1); len(got) != 1 {
		t.Fatalf("limit 1 gave %d rows", len(got))
	}
	if after := dirListing(t, src.Container); strings.Join(before, ",") != strings.Join(after, ",") {
		t.Fatalf("search changed the source folder: %v -> %v", before, after)
	}
}

func TestSearchChatsWorksWhileTheAppHoldsALog(t *testing.T) {
	src := twoChats(t, sourceOpts{wal: true})
	got, err := desktopdb.SearchChats(src.Path, "allowed", 20)
	if err != nil || len(got) != 1 || got[0].JID != allowedJID {
		t.Fatalf("search = %+v, %v", got, err)
	}
}

func TestSearchChatsReportsMissingSource(t *testing.T) {
	_, err := desktopdb.SearchChats(filepath.Join(t.TempDir(), "none.sqlite"), "x", 5)
	if !errors.Is(err, desktopdb.ErrSourceNotFound) || desktopdb.StateOf(err) != desktopdb.StateSourceNotFound {
		t.Fatalf("err = %v", err)
	}
}
