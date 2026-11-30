package sshgate

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/efuturetoday/nocturn/internal/netgate"
)

// ErrPattern is wrapped by every refusal of ValidatePattern.
var ErrPattern = errors.New("not an ssh pattern")

// Endpoint is where a command runs: a login on a host, with the port when it is not 22.
type Endpoint struct {
	User string
	// Host is lower-case, without a trailing dot; Port is "" for 22.
	Host string
	Port string
}

// ParseEndpoint reads "[user@]host[:port]" as a tool's argument or a secret's destination says it.
// The host is a name or an IPv4 address (letters, digits, '.', '-', '_'), folded to lower case; port
// 22 is dropped, so "fw.example:22" and "fw.example" are one endpoint. A user is optional here.
func ParseEndpoint(s string) (Endpoint, error) {
	var e Endpoint
	rest := strings.TrimSpace(s)
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		e.User, rest = rest[:at], rest[at+1:]
		if !validUser(e.User) {
			return Endpoint{}, fmt.Errorf("user %q: letters, digits, '.', '_' and '-', not starting with '-'", e.User)
		}
	}
	if h, p, ok := strings.Cut(rest, ":"); ok {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return Endpoint{}, fmt.Errorf("port %q is not a port", p)
		}
		rest = h
		if n != 22 {
			e.Port = p
		}
	}
	e.Host = strings.TrimSuffix(strings.ToLower(rest), ".")
	if !validHost(e.Host) {
		return Endpoint{}, fmt.Errorf("host %q: a name or an IPv4 address", rest)
	}
	return e, nil
}

// Address is the host with its port, as the permission tree and a secret's destinations name it:
// "fw.example", "fw.example:2222".
func (e Endpoint) Address() string {
	if e.Port == "" {
		return e.Host
	}
	return e.Host + ":" + e.Port
}

// Dial is the address to connect to, the port always stated.
func (e Endpoint) Dial() string {
	port := e.Port
	if port == "" {
		port = "22"
	}
	return e.Host + ":" + port
}

func (e Endpoint) String() string {
	if e.User == "" {
		return e.Address()
	}
	return e.User + "@" + e.Address()
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 || strings.HasPrefix(h, ".") || strings.HasPrefix(h, "-") || strings.Contains(h, "..") {
		return false
	}
	for _, r := range h {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func validUser(u string) bool {
	if u == "" || len(u) > 64 || u[0] == '-' {
		return false
	}
	for _, r := range u {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// Target is the Target of a Kind check: "<user>@<host> <command>", the command in its canonical form
// (Argv.String). The user is the login the secret names, never one the model chose.
func Target(e Endpoint, argv Argv) string { return e.String() + " " + argv.String() }

// SplitTarget reads a Target back: the endpoint and the command's words.
func SplitTarget(target string) (Endpoint, Argv, bool) {
	at, cmd, ok := strings.Cut(target, " ")
	if !ok {
		return Endpoint{}, nil, false
	}
	e, err := ParseEndpoint(at)
	if err != nil || e.User == "" {
		return Endpoint{}, nil, false
	}
	argv, err := Parse(cmd)
	if err != nil {
		return Endpoint{}, nil, false
	}
	return e, argv, true
}

// pattern is a parsed rule pattern: who and where, then the command's words.
type pattern struct {
	user  string // "" or "*" for any login
	host  string // a netgate pattern, with ":port" when not 22
	words []word
}

// parsePattern reads "<[user@]host pattern> <command pattern>". The host pattern is netgate's ("*",
// "*.example.com" or a host) with an optional port; the user is a login or "*". The command pattern
// is a command whose unquoted * and ? are wildcards; a word that is one unquoted * matches any one
// word, and as the last word any number of further words, none included.
func parsePattern(p string) (pattern, error) {
	at, cmd, ok := strings.Cut(strings.TrimSpace(p), " ")
	if !ok || strings.TrimSpace(cmd) == "" {
		return pattern{}, fmt.Errorf("%w: %q names no command: write \"<host> <command>\", \"<host> *\" for every command", ErrPattern, p)
	}
	var out pattern
	if u, h, ok := strings.Cut(at, "@"); ok {
		if u != "*" && !validUser(u) {
			return pattern{}, fmt.Errorf("%w: user %q", ErrPattern, u)
		}
		out.user, at = u, h
	}
	host, port, hasPort := strings.Cut(at, ":")
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	switch {
	case host == "*":
	case strings.HasPrefix(host, "*."):
		if !validHost(host[2:]) || !strings.Contains(host[2:], ".") {
			return pattern{}, fmt.Errorf("%w: host %q: a * stands for the subdomains of a domain, *.example.com", ErrPattern, host)
		}
	case !validHost(host):
		return pattern{}, fmt.Errorf("%w: host %q", ErrPattern, host)
	}
	if hasPort {
		if host == "*" {
			return pattern{}, fmt.Errorf("%w: \"*\" is every host on every port already", ErrPattern)
		}
		e, err := ParseEndpoint("x:" + port)
		if err != nil {
			return pattern{}, fmt.Errorf("%w: %w", ErrPattern, err)
		}
		if e.Port != "" {
			host += ":" + e.Port
		}
	}
	out.host = host
	words, err := lex(cmd, true)
	if err != nil {
		return pattern{}, fmt.Errorf("%w: %w", ErrPattern, err)
	}
	out.words = words
	return out, nil
}

// ValidatePattern refuses what Match would never let cover a target: a pattern without a command, a
// malformed host or user, a command a shell would have to interpret. "*" alone is valid: every
// endpoint and every command, a blank cheque the owner writes out.
func ValidatePattern(p string) error {
	if p == "*" {
		return nil
	}
	_, err := parsePattern(p)
	return err
}

// Match reports whether a rule's pattern covers a target: "*" covers every target; otherwise the
// user (when the pattern names one), the host by netgate.Match, and the command word by word. In a
// word, * matches any run of characters and ? one, neither of them "/" nor a "." that starts a path
// segment, as a shell's pathname glob would ("/var/log/*" covers neither "/var/log/a/b" nor
// "/var/log/.."). A malformed pattern or target covers nothing. It is the matcher of the permission
// tree's ssh target type.
func Match(pat, target string) bool {
	if pat == "*" {
		return target != ""
	}
	e, argv, ok := SplitTarget(target)
	if !ok {
		return false
	}
	p, err := parsePattern(pat)
	if err != nil {
		return false
	}
	if p.user != "" && p.user != "*" && p.user != e.User {
		return false
	}
	if !netgate.Match(p.host, e.Address()) {
		return false
	}
	return matchWords(p.words, argv)
}

// matchWords matches a command pattern's words against a command's.
func matchWords(ps []word, argv Argv) bool {
	for i, p := range ps {
		if p.star() && i == len(ps)-1 {
			return true // any number of further words, none included
		}
		if i >= len(argv) {
			return false
		}
		if !p.star() && !matchWord(p, argv[i]) {
			return false
		}
	}
	return len(ps) == len(argv)
}

// matchWord matches one pattern word against one word of a command: m[i][j] is whether the first i
// tokens match the first j characters. A wildcard never takes a "/" or a "." that starts a segment.
func matchWord(p word, s string) bool {
	rs := []rune(s)
	segStart := func(j int) bool { return j == 0 || rs[j-1] == '/' }
	takes := func(j int) bool { return rs[j] != '/' && (rs[j] != '.' || !segStart(j)) }
	prev := make([]bool, len(rs)+1)
	prev[0] = true
	for _, t := range p {
		next := make([]bool, len(rs)+1)
		switch {
		case t.wild && t.r == '*':
			next[0] = prev[0]
			for j := 1; j <= len(rs); j++ {
				next[j] = prev[j] || (next[j-1] && takes(j-1))
			}
		case t.wild:
			for j := 1; j <= len(rs); j++ {
				next[j] = prev[j-1] && takes(j-1)
			}
		default:
			for j := 1; j <= len(rs); j++ {
				next[j] = prev[j-1] && rs[j-1] == t.r
			}
		}
		prev = next
	}
	return prev[len(rs)]
}

// Suggest lists the widenings an answer may choose instead of the exact target: the same command's
// first word or two with any arguments after them ("admin@fw docker ps *" for "docker ps -a"), and
// the same command on the parent domain's hosts. It never offers every command: "<host> *" is
// something the owner writes out. Nor does it widen a command whose first words name a runner
// (runners: "sh -c *", "python3 *", "sudo *" would each be every command): those keep their exact
// words, on the host or its parent domain.
func Suggest(target string) []string {
	e, argv, ok := SplitTarget(target)
	if !ok {
		return nil
	}
	var out []string
	if n := min(len(argv)-1, 2); n >= 1 && !runsACommand(argv[:n]) {
		out = append(out, e.String()+" "+argv[:n].String()+" *")
	}
	for _, wide := range netgate.Suggest(e.Host) {
		host := wide
		if e.Port != "" {
			host += ":" + e.Port
		}
		out = append(out, e.User+"@"+host+" "+argv.String())
	}
	return out
}
