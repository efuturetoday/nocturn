package sshgate

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ErrCommand is wrapped by every refusal of Parse: a command that is not one plain command line.
var ErrCommand = errors.New("not one plain command")

// maxCommand bounds a command line, so a target stays something a person can read on a phone.
const maxCommand = 8 << 10

// Argv is a command as the words it runs with: Argv[0] is the program, the rest its arguments. No
// shell has interpreted it and none will: Wire quotes every word, so the remote login shell, which
// runs every SSH exec and must be POSIX sh-compatible, sees exactly these words.
type Argv []string

// Parse reads a command line into its words, with the quoting a POSIX shell has and nothing else:
// single quotes, double quotes (in which \" \\ \$ and \` are escapes) and a backslash before any
// character. Everything a shell would do beyond splitting words is refused rather than passed on,
// unquoted: operators (; & | < > ( )), expansions ($ `), globs (* ? [ ]), braces, a tilde, a comment
// and "!". So is a control character anywhere, a newline included, a word that never ends, and an
// empty command. A refusal says what to quote, or that a pipeline is `sh -c '…'`, a command of its
// own that a rule must allow by its name.
//
// A word that holds a backslash is refused too, however it was quoted: Wire's single quotes keep
// one literal only for a POSIX shell, and a login shell that reads "\'" inside them as an escape
// (fish) pairs the quotes differently: the word a\';reboot;# would run reboot there.
func Parse(line string) (Argv, error) {
	if len(line) > maxCommand {
		return nil, fmt.Errorf("%w: longer than %d bytes", ErrCommand, maxCommand)
	}
	words, err := lex(line, false)
	if err != nil {
		return nil, err
	}
	out := make(Argv, len(words))
	for i, w := range words {
		out[i] = w.literal()
		if strings.ContainsRune(out[i], '\\') {
			return nil, fmt.Errorf("%w: the word %q holds a backslash, which a login shell other than POSIX sh reads as an escape even inside quotes; "+
				"quote with single quotes instead ('a b', '$HOME') and leave the backslash out (grep -F 'a.b' rather than 'a\\.b')", ErrCommand, out[i])
		}
	}
	return out, nil
}

// String is the command's canonical form, the one a target and a rule show: a word of only safe
// characters as it is, any other in single quotes ('it'\”s'). Parse reads it back to the same words.
func (a Argv) String() string {
	var b strings.Builder
	for i, w := range a {
		if i > 0 {
			b.WriteByte(' ')
		}
		if safeWord(w) {
			b.WriteString(w)
		} else {
			quote(&b, w)
		}
	}
	return b.String()
}

// Wire is what is sent as the exec request's command: every word single-quoted, the program too, so
// the login shell on the other side recognises no keyword, alias, assignment or operator in it and
// runs the program with exactly these arguments.
func (a Argv) Wire() string {
	var b strings.Builder
	for i, w := range a {
		if i > 0 {
			b.WriteByte(' ')
		}
		quote(&b, w)
	}
	return b.String()
}

func quote(b *strings.Builder, w string) {
	b.WriteByte('\'')
	b.WriteString(strings.ReplaceAll(w, "'", `'\''`))
	b.WriteByte('\'')
}

// safeWord reports whether w can stand unquoted in the canonical form: not empty, and only letters,
// digits and _ @ % + = : , . / - (none of which a shell treats specially in the middle of a word).
func safeWord(w string) bool {
	if w == "" {
		return false
	}
	for _, r := range w {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_@%+=:,./-", r):
		default:
			return false
		}
	}
	return true
}

// token is one character of a word: a literal, or in a pattern an unquoted * or ?.
type token struct {
	r    rune
	wild bool // r is '*' or '?' and was unquoted in a pattern
}

type word []token

func (w word) literal() string {
	var b strings.Builder
	for _, t := range w {
		b.WriteRune(t.r)
	}
	return b.String()
}

// star reports whether the word is one unquoted * and nothing else.
func (w word) star() bool { return len(w) == 1 && w[0].wild && w[0].r == '*' }

// shellChars are refused unquoted, with what a shell would have made of them. In a pattern * and ?
// are wildcards instead.
var shellChars = map[rune]string{
	';': "an operator", '&': "an operator", '|': "a pipe", '<': "a redirection", '>': "a redirection",
	'(': "a subshell", ')': "a subshell", '$': "an expansion", '`': "a command substitution",
	'*': "a glob", '?': "a glob", '[': "a glob", ']': "a glob", '{': "a brace expansion",
	'}': "a brace expansion", '~': "the home directory", '#': "a comment", '!': "a negation",
}

// lex splits line into words. In a pattern, unquoted * and ? become wildcards.
func lex(line string, pattern bool) ([]word, error) {
	if !utf8.ValidString(line) {
		return nil, fmt.Errorf("%w: not valid UTF-8", ErrCommand)
	}
	for _, r := range line {
		if r < ' ' || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == ' ' || r == ' ' {
			return nil, fmt.Errorf("%w: a control character (%U); a command is one line", ErrCommand, r)
		}
	}
	var (
		words []word
		cur   word
		in    bool // inside a word
	)
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == ' ':
			if in {
				words, cur, in = append(words, cur), nil, false
			}
		case r == '\'':
			in = true
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur = append(cur, token{r: rs[j]})
				j++
			}
			if j == len(rs) {
				return nil, fmt.Errorf("%w: a single quote that never closes", ErrCommand)
			}
			i = j
		case r == '"':
			in = true
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				switch c := rs[j]; {
				case c == '\\' && j+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[j+1]):
					j++
					cur = append(cur, token{r: rs[j]})
				case c == '$' || c == '`':
					return nil, fmt.Errorf("%w: %q inside double quotes would be %s; nothing is expanded here, so put it in single quotes to pass it as it is", ErrCommand, c, shellChars[c])
				default:
					cur = append(cur, token{r: c})
				}
			}
			if j == len(rs) {
				return nil, fmt.Errorf("%w: a double quote that never closes", ErrCommand)
			}
			i = j
		case r == '\\':
			if i+1 == len(rs) {
				return nil, fmt.Errorf("%w: a backslash at the end", ErrCommand)
			}
			in = true
			i++
			cur = append(cur, token{r: rs[i]})
		case pattern && (r == '*' || r == '?'):
			in = true
			cur = append(cur, token{r: r, wild: true})
		default:
			if what, ok := shellChars[r]; ok {
				return nil, fmt.Errorf("%w: an unquoted %q would be %s, and no shell runs this command: quote it to pass it as it is, or run a pipeline as sh -c '…' (which a rule must allow by its name)", ErrCommand, r, what)
			}
			in = true
			cur = append(cur, token{r: r})
		}
	}
	if in {
		words = append(words, cur)
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("%w: an empty command", ErrCommand)
	}
	if !pattern && words[0].literal() == "" {
		return nil, fmt.Errorf("%w: an empty program name", ErrCommand)
	}
	return words, nil
}
