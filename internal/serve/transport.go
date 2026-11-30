package serve

import (
	"net"
	"net/http"
	"strings"
)

// Whether a connection can carry something nobody else on the network may read, or that the owner
// accepts crossing it.
//
// The daemon speaks plain HTTP and WebSocket: there is no TLS yet (docs: remote access), so a phone on
// the LAN talks to it in clear, its bearer included. That is accepted for chats and approvals, whose
// worst case is someone on the network reading along and replaying a bearer the owner can revoke. A
// value that opens something else (a password store's API key and master password, a token, a
// plugin's key) is sent only over a connection that is private: TLS, this machine, or a peer on the
// home network itself. On the home network such a value crosses it unencrypted; the owner accepts
// that (`.agents/docs/model.md`, rule 6), and nothing configures it. A peer on the internet never
// qualifies, and so the commands that carry one ask this first.

// privateTransport reports whether what travels over r's connection may carry a secret's value: it
// came over TLS, from this machine itself, or straight from a peer in a private address range.
//
// "This machine" is the peer address being a loopback address or one of this host's own: a packet
// from the host to itself never leaves it, and a peer on the LAN cannot pose as one (the handshake's
// answer would go to the host, not to it). A proxy on this machine is believed about the hop before
// it only when it says that hop was https or wss (X-Forwarded-Proto or Forwarded's proto); a request that
// was forwarded without saying how is not private, since the hop from the client could have been
// plain. A proxy that forwards without any of those headers looks like a client on this machine and
// is taken for one: a proxy in front of nocturn has to say what it terminated.
//
// "The home network" is the direct peer in a private range (IPv4 RFC 1918 and link-local, IPv6 unique
// local and link-local: net.IP.IsPrivate, IsLinkLocalUnicast), and only when it forwards nothing: a
// peer there that names another hop is a proxy for someone who may be anywhere, and what it says of
// that hop is not believed.
func privateTransport(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	host, _, _ = strings.Cut(host, "%") // an IPv6 zone
	ip := net.ParseIP(host)
	switch {
	case ip == nil:
		return false
	case ownAddress(ip):
		return forwardedPrivately(r.Header)
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return !forwarded(r.Header)
	default:
		return false
	}
}

// ownAddress reports whether ip is loopback or an address of one of this host's interfaces.
func ownAddress(ip net.IP) bool {
	if ip.IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// forwardedPrivately reports whether a request from this machine reached it privately all the way: it
// was not forwarded at all, or every hop a proxy names was https.
func forwardedPrivately(h http.Header) bool {
	var protos []string
	for _, v := range h.Values("X-Forwarded-Proto") {
		for p := range strings.SplitSeq(v, ",") {
			protos = append(protos, strings.TrimSpace(p))
		}
	}
	for _, v := range h.Values("Forwarded") {
		for elem := range strings.SplitSeq(v, ",") {
			for pair := range strings.SplitSeq(elem, ";") {
				k, val, ok := strings.Cut(strings.TrimSpace(pair), "=")
				if ok && strings.EqualFold(k, "proto") {
					protos = append(protos, strings.Trim(val, `"`))
				}
			}
		}
	}
	if !forwarded(h) {
		return true
	}
	if len(protos) == 0 {
		return false
	}
	for _, p := range protos {
		// Some proxies name a WebSocket's scheme: wss is https's.
		if !strings.EqualFold(p, "https") && !strings.EqualFold(p, "wss") {
			return false
		}
	}
	return true
}

// forwarded reports whether a request names a hop before the peer it came from.
func forwarded(h http.Header) bool {
	return h.Get("X-Forwarded-Proto") != "" || len(h.Values("Forwarded")) > 0 ||
		h.Get("X-Forwarded-For") != "" || h.Get("X-Real-Ip") != "" || h.Get("X-Forwarded-Host") != ""
}
