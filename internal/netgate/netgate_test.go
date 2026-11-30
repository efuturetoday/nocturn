package netgate_test

import (
	"reflect"
	"testing"

	"github.com/efuturetoday/nocturn/internal/netgate"
)

func TestMatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		pattern, host string
		want          bool
	}{
		{"*", "anything.example", true},
		{"api.example.com", "api.example.com", true},
		{"api.example.com", "www.example.com", false},
		{"*.example.com", "example.com", true},
		{"*.example.com", "api.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "badexample.com", false}, // a suffix, but not a subdomain
		{"*.example.com", "example.com.evil.net", false},
		{"*.example.com:8443", "api.example.com:8443", true},
		{"*.example.com", "api.example.com:8443", false}, // the port is part of the host
		{"example.*", "example.com", false},              // only a leading "*." is a wildcard
		{"example.com", "api.example.com", false},        // an exact host covers no subdomain
		{"*.example.com", "example.org", false},
		{"", "example.com", false}, // an empty pattern covers nothing
	} {
		if got := netgate.Match(tc.pattern, tc.host); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.pattern, tc.host, got, tc.want)
		}
	}
}

func TestSuggest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		host string
		want []string
	}{
		{"api.example.com", []string{"*.example.com"}},
		{"a.b.example.com", []string{"*.example.com"}},
		{"api.example.com:8443", []string{"*.example.com:8443"}},
		{"example.com", nil},
		{"localhost", nil},
		{"", nil},
	} {
		if got := netgate.Suggest(tc.host); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Suggest(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

// The suggested widening covers the host it was made for, or the grant would not stop the next ask.
func TestSuggestionCoversHost(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"api.example.com", "a.b.example.com", "api.example.com:8443"} {
		for _, g := range netgate.Suggest(host) {
			if !netgate.Match(g, host) {
				t.Errorf("suggestion %q does not cover %q", g, host)
			}
		}
	}
}
