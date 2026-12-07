// Package admin holds the logic behind the allow, status and wipe subcommands.
// Allow and wipe change what Claude can read or destroy local data, so they
// run only for a person at a terminal who types a confirmation word.
//
// Limit: a process that fakes a terminal (script, expect) or edits
// allowlist.json directly gets around this gate. The gate stops the supported
// path, including Claude's Bash tool, which has no terminal. It is not a
// boundary against code already running as the same user.
package admin

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Exit codes shared by the subcommands.
const (
	ExitOK         = 0
	ExitFailed     = 1
	ExitPartial    = 2 // a step failed but local data is gone
	ExitNoTerminal = 3
	ExitAborted    = 4
)

// Confirmation words.
const (
	WordAllow = "ALLOW"
	WordWipe  = "WIPE"
)

const noTerminalMessage = "This command must be run by Kelvin in Terminal."

// IO is the terminal the command talks to.
type IO struct {
	In         io.Reader
	Out        io.Writer
	IsTerminal func() bool
}

// SystemIO uses the process streams; a terminal means both stdin and stdout are one.
func SystemIO() IO {
	return IO{
		In:  os.Stdin,
		Out: os.Stdout,
		IsTerminal: func() bool {
			return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) // #nosec G115 -- file descriptors are small
		},
	}
}

// requireTerminal prints the refusal and returns false when there is no terminal.
func (c IO) requireTerminal() bool {
	if c.IsTerminal != nil && c.IsTerminal() {
		return true
	}
	say(c.Out, noTerminalMessage)
	return false
}

// prompter reads answers line by line from one buffered reader.
type prompter struct {
	r   *bufio.Reader
	out io.Writer
}

func newPrompter(c IO) *prompter { return &prompter{r: bufio.NewReader(c.In), out: c.Out} }

// ask prints the question and returns the trimmed line. EOF returns "" and false.
func (p *prompter) ask(question string) (string, bool) {
	_, _ = fmt.Fprint(p.out, question)
	line, err := p.r.ReadString('\n')
	if err != nil && line == "" {
		say(p.out)
		return "", false
	}
	return strings.TrimSpace(line), true
}

// confirm requires the exact word.
func (p *prompter) confirm(word string) bool {
	got, ok := p.ask("Type " + word + " to confirm: ")
	return ok && got == word
}

// say and sayf write to the terminal; a broken terminal is not worth failing a command over.
func say(w io.Writer, a ...any) { _, _ = fmt.Fprintln(w, a...) }

func sayf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
