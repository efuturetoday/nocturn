package plugin

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// maxHosts bounds how many hosts a plugin may declare: a reach the owner reads host by host.
const maxHosts = 16

// hostsPoint is "hosts": the exact hosts the plugin's code reaches through the base tools it uses
// that take a host (http_read, http_write, dns_resolve, ping). With them, the plugin's own column
// allows those tools on these hosts only instead of on every host, and a widget or a watch over one
// of its tools lists them in its request, so the owner sees every host before the first call.
type hostsPoint struct{}

var _ Point = (*hostsPoint)(nil)

func (hostsPoint) Name() string { return "hosts" }

func (hostsPoint) Validate(m Manifest) error {
	if len(m.Hosts) > maxHosts {
		return fmt.Errorf("%d hosts, at most %d", len(m.Hosts), maxHosts)
	}
	var errs []error
	seen := map[string]bool{}
	for _, h := range m.Hosts {
		switch err := validHost(h); {
		case err != nil:
			errs = append(errs, fmt.Errorf("%q: %w", h, err))
		case seen[h]:
			errs = append(errs, fmt.Errorf("%q given twice", h))
		}
		seen[h] = true
	}
	if len(m.Hosts) > 0 {
		// A credential bound to a host the code never reaches would be stored and never sent.
		for _, c := range m.Credentials {
			if c.Host == "" || strings.Contains(c.Host, "{{") {
				continue // a household's own address, known only once configured
			}
			if !slices.ContainsFunc(m.Hosts, func(h string) bool { return covers(c.Host, h) }) {
				errs = append(errs, fmt.Errorf("credential %q is bound to %s, which none of the hosts is", c.Name, c.Host))
			}
		}
	}
	return errors.Join(errs...)
}

// validHost refuses anything but one exact host as a request's URL names it (net/url's Host, which
// the network gate matches as it is written): lowercase, no scheme, path, user or wildcard, a port
// only when it is a number written as URLs write it. A port with leading zeros, or the default port
// of http or https, is refused: a URL normalised by its parser names such a host without them, and
// the gate would then see another host than the one declared.
func validHost(h string) error {
	switch {
	case h == "":
		return errors.New("empty")
	case h != strings.ToLower(h):
		return errors.New("not lowercase")
	case strings.ContainsAny(h, "*?[]"):
		return errors.New("a pattern, not one exact host")
	case strings.ContainsFunc(h, func(r rune) bool { return r <= ' ' || r == 0x7f }):
		return errors.New("contains a space or a control character")
	}
	u, err := url.Parse("https://" + h)
	if err != nil || u.Host != h || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("not a bare host (no scheme, path or user)")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		switch {
		case err != nil || n < 1 || n > 65535:
			return errors.New("not a port")
		case strconv.Itoa(n) != p:
			return errors.New("a port with leading zeros (a URL writes " + strconv.Itoa(n) + ")")
		case n == 80 || n == 443:
			return errors.New("the default port of http or https (a URL leaves it out: declare the bare host)")
		}
	} else if strings.HasSuffix(h, ":") {
		return errors.New("an empty port")
	}
	if strings.HasPrefix(u.Hostname(), ".") || strings.HasSuffix(u.Hostname(), ".") || strings.Contains(u.Hostname(), "..") {
		return errors.New("an empty label")
	}
	return nil
}

// covers reports whether a credential's host ("api.example.com" or "*.example.com") is bound to host.
func covers(pattern, host string) bool {
	pattern = strings.ToLower(pattern)
	if suffix, ok := strings.CutPrefix(pattern, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return pattern == host
}

// DeclaredHosts is the hosts the plugin declares its code reaches, sorted; nil when it declares none
// (its code may then reach every host its uses allow).
func (m Manifest) DeclaredHosts() []string {
	if len(m.Hosts) == 0 {
		return nil
	}
	return slices.Sorted(slices.Values(m.Hosts))
}
