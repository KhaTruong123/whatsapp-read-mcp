package render

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxMessageChars is how many characters of one message are kept.
	MaxMessageChars = 4000
	// TagName is the element that wraps every message.
	TagName = "whatsapp_message_untrusted"
	// PathTagName is the element that wraps a media file path.
	PathTagName = "whatsapp_media_path_untrusted"
	// MaxSenderChars is how many characters of a sender name are kept.
	MaxSenderChars = 100
)

// Message is one message ready to wrap. Every field except FromMe is untrusted
// text written by other people; ChatLabel is the allowlist label.
type Message struct {
	ChatLabel string
	Sender    string
	Number    string
	Time      string
	ID        string
	FromMe    bool
	Text      string
}

// SafeText makes message text safe for any output: hidden characters shown,
// then cut at MaxMessageChars with a note.
func SafeText(s string) string {
	s = Visible(s)
	n := utf8.RuneCountInString(s)
	if n <= MaxMessageChars {
		return s
	}
	cut := 0
	for i := range s {
		if cut == MaxMessageChars {
			return s[:i] + fmt.Sprintf("[truncated: %d more characters]", n-MaxMessageChars)
		}
		cut++
	}
	return s
}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

var attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", "&#10;", "\r", "&#13;", "\t", "&#9;")

// EscapeText escapes element content so no tag can be forged in it.
func EscapeText(s string) string { return textEscaper.Replace(s) }

// EscapeAttr makes a value safe inside a double-quoted attribute.
func EscapeAttr(s string) string { return attrEscaper.Replace(Visible(s)) }

// senderName keeps a stranger called "me" from looking like the account owner.
func senderName(m Message) string {
	if m.FromMe {
		return "me"
	}
	if strings.EqualFold(strings.TrimSpace(m.Sender), "me") {
		return "[sender named me]"
	}
	return capChars(Visible(m.Sender), MaxSenderChars)
}

// capChars cuts s to n characters and marks the cut.
func capChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos] + "[truncated]"
		}
		i++
	}
	return s
}

// WrapPath renders a media file path inside its own untrusted element, because
// the file name comes from the sender.
func WrapPath(path string) string {
	return fmt.Sprintf("<%s>%s</%s>", PathTagName, EscapeText(SafeText(path)), PathTagName)
}

// WrapMessage renders one message inside the untrusted element.
func WrapMessage(m Message) string {
	return fmt.Sprintf("<%s chat=\"%s\" sender=\"%s\" number=\"%s\" ts=\"%s\" id=\"%s\" from_me=\"%t\">\n%s\n</%s>",
		TagName, EscapeAttr(m.ChatLabel), EscapeAttr(senderName(m)), EscapeAttr(m.Number),
		EscapeAttr(m.Time), EscapeAttr(m.ID), m.FromMe, EscapeText(SafeText(m.Text)), TagName)
}
