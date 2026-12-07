// Package render turns stored messages into text that is safe to show a model:
// markup is escaped, hidden characters are made visible, long text is cut, and
// times are in Saigon time.
package render

import (
	"fmt"
	"slices"
	"strings"
)

// isInvisible reports code points that can hide text or reorder it on screen.
func isInvisible(r rune) bool { return hidden(r, true) }

// hidden is isInvisible with a choice for newline and tab: message text keeps
// them, a single terminal line must not.
func hidden(r rune, keepLayout bool) bool {
	switch {
	case r < 0x20:
		return !keepLayout || (r != '\n' && r != '\t')
	case r >= 0x7F && r <= 0x9F:
		return true
	case r == 0x061C:
		return true
	case r >= 0x200B && r <= 0x200F:
		return true
	case r >= 0x2028 && r <= 0x202E:
		return true
	case r >= 0x2060 && r <= 0x2064:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0xFEFF:
		return true
	case r >= 0xE0000 && r <= 0xE007F:
		return true
	}
	return false
}

// Visible replaces hidden code points with [U+XXXX] and invalid UTF-8 with U+FFFD.
func Visible(s string) string { return visible(s, true) }

// VisibleLine is Visible for one line on a terminal: newline and tab are also
// shown as [U+XXXX], so a text cannot start a fake line of its own.
func VisibleLine(s string) string { return visible(s, false) }

func visible(s string, keepLayout bool) string {
	s = strings.ToValidUTF8(s, "�")
	if !slices.ContainsFunc([]rune(s), func(r rune) bool { return hidden(r, keepLayout) }) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		if hidden(r, keepLayout) {
			fmt.Fprintf(&b, "[U+%04X]", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ContainsInvisible reports whether s still holds a hidden code point.
func ContainsInvisible(s string) bool {
	for _, r := range s {
		if isInvisible(r) {
			return true
		}
	}
	return false
}
