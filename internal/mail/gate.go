// Package mail is the household's mailbox: reading it, and sending from it.
//
// The two halves are deliberately unequal. Reading is ungated — context, never authority, on the same
// reading as memory_read and knowledge_search — while sending gates on SendKind with the RECIPIENT as
// the target. See ADR-17 for why that is its own kind rather than a net action. A message may carry
// files nocturn holds — a workspace path, read through the gate as a read, or a kept file the
// conversation carries — and a received one's attachments are listed, and saved into the workspace
// as a file write (ADR-42).
package mail

import (
	"strings"

	"github.com/efuturetoday/nocturn/internal/kinds"
)

// SendKind is the gate Kind a message leaving the household is checked against. Its Target is the
// recipient address — one Check per recipient, because "send to these three?" is not a question a
// person can answer on a phone.
//
// It is not netgate.Kind, whose Target is a host. The host of an SMTP submission is the household's
// own provider, so a remembered yes for it would stand for every future message to everyone; the
// recipient is what the human is actually deciding about.
const SendKind = "mail.send"

// SendSpec registers SendKind. A send asks even in a chat somebody is watching, unlike a memory note,
// because there is no afterwards: seeing the call in the transcript buys "after", and a message that
// has reached a third party cannot be taken back. Voice may not send at all.
var SendSpec = kinds.Spec{Kind: SendKind, Attended: kinds.Ask, Unattended: kinds.Ask, Voice: false, Target: "address"}

// AddressMatch reports whether a granted pattern covers a recipient address: "*" any, an exact
// address, or a "*@domain" wildcard over one domain. It is the matcher of the permission tree's address target type.
//
// Comparison folds case, including the local part: a grant for "Chef@firma.de" covers
// "chef@firma.de" and the other way round. That is not what RFC 5321 says — a local part is the
// destination host's business and may be case-sensitive — but a grant is a sentence a human typed,
// and to a person those are one address. Comparing exactly would ask them again for something they
// believe they already answered.
//
// An empty address matches nothing, and so does an empty pattern: a permission must never follow from
// something being absent.
func AddressMatch(pattern, addr string) bool {
	if pattern == "" || addr == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if domain, ok := strings.CutPrefix(pattern, "*@"); ok {
		// Split on "@" rather than testing a suffix: a suffix check would let "*@firma.de" cover
		// "chef@evilfirma.de", which is the same trick "."+base guards against on the net axis.
		return domain != "" && strings.EqualFold(domainOf(addr), domain)
	}
	return strings.EqualFold(pattern, addr)
}

// SendSuggestions is the one widening beyond the single address an answer may choose: everyone at
// that domain, "chef@firma.de" -> "*@firma.de". No suggestion for an address without a domain, and never a
// bare "*" — allowing every recipient is something a person has to write out.
func SendSuggestions(addr string) []string {
	if d := domainOf(addr); d != "" {
		return []string{"*@" + d}
	}
	return nil
}

// domainOf returns the part after the last "@", or "" when there is none. The LAST one, because a
// quoted local part may legally contain an "@" while the domain never does.
func domainOf(addr string) string {
	if i := strings.LastIndex(addr, "@"); i >= 0 && i < len(addr)-1 {
		return addr[i+1:]
	}
	return ""
}
