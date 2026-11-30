// Package netgate is what a host means to the gate. Every tool that reaches the network — http_read,
// http_write, dns_resolve, ping, and every remote MCP call — checks the one Kind defined here, with
// the host as Target; the permission tree decides it per tool, a host pattern under the tool's node
// matched by Match (ADR-4, ADR-9, ADR-29).
package netgate

import (
	"strings"

	"github.com/efuturetoday/nocturn/internal/kinds"
)

// Kind is the gate Kind of every network reach. Its Target is a host, with the port when the URL
// states one (net/url's Host), so "api.example.com:8443" and "api.example.com" are different hosts.
const Kind = "net"

// Spec registers Kind: a network reach asks wherever somebody could answer, because it is how anything
// leaves the machine. Voice may use it: a spoken session's cage holds only read tools on it.
var Spec = kinds.Spec{Kind: Kind, Attended: kinds.Ask, Unattended: kinds.Ask, Voice: true, Target: "host"}

// Match reports whether a granted host pattern covers a target host: "*" covers any host, an equal
// host covers itself, and "*.example.com" covers example.com and every subdomain of it. Nothing else
// matches. It is the matcher of the permission tree's host target type.
func Match(pattern, host string) bool {
	if pattern == "*" || pattern == host {
		return true
	}
	if domain, ok := strings.CutPrefix(pattern, "*."); ok {
		return host == domain || strings.HasSuffix(host, "."+domain)
	}
	return false
}

// Suggest is the one widening beyond the exact host an answer may choose: the whole parent domain
// ("api.example.com" -> "*.example.com"). A host without a subdomain ("example.com", "localhost")
// yields none. The parent is the last two labels, a deliberate heuristic rather than a public-suffix
// parse: the human sees the suggestion and confirms it.
func Suggest(host string) []string {
	labels := strings.Split(host, ".")
	if len(labels) < 3 {
		return nil
	}
	return []string{"*." + strings.Join(labels[len(labels)-2:], ".")}
}
