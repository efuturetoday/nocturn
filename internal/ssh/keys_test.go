package ssh_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/ssh"
	"github.com/efuturetoday/nocturn/internal/ssh/sshtest"
	"github.com/efuturetoday/nocturn/internal/sshgate"
)

func TestLogins(t *testing.T) {
	l := ssh.Logins{}
	addrs := l.AddDestinations([]secret.Destination{
		{Scheme: "ssh", User: "admin", Host: "fw.example"},
		{Scheme: "ssh", User: "root", Host: "fw.example"},
		{Scheme: "ssh", User: "deploy", Host: "nas.example", Port: "2222"},
		{Host: "bare.example"},
		{Scheme: "https", Host: "web.example"},
	})
	if want := []string{"fw.example", "nas.example:2222", "bare.example"}; !slices.Equal(addrs, want) {
		t.Fatalf("addresses %q, want %q", addrs, want)
	}
	pick := func(endpoint string) (string, error) {
		at, err := sshgate.ParseEndpoint(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		return l.Pick("k", at)
	}
	if u, err := pick("nas.example:2222"); err != nil || u != "deploy" {
		t.Errorf("one login: %q, %v", u, err)
	}
	if u, err := pick("root@fw.example"); err != nil || u != "root" {
		t.Errorf("a named login: %q, %v", u, err)
	}
	for endpoint, want := range map[string]string{
		"fw.example":       "as admin, root",
		"other@fw.example": "does not log in as other",
		"bare.example":     "names no login",
		"web.example":      "not a destination",
		"nas.example":      "not a destination",
	} {
		if _, err := pick(endpoint); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", endpoint, err, want)
		}
	}
}

func TestCheckStored(t *testing.T) {
	priv, _ := sshtest.NewKey(t)
	hosts, err := ssh.CheckStored("deploy", []string{"NAS.example:22", "fw.example:2222"}, sshtest.PEM(t, priv, ""))
	if err != nil || !slices.Equal(hosts, []string{"nas.example", "fw.example:2222"}) {
		t.Fatalf("CheckStored = %q, %v", hosts, err)
	}
	if _, err := ssh.CheckStored("", []string{"nas.example"}, sshtest.PEM(t, priv, "")); err == nil {
		t.Error("stored a key without a user")
	}
	if _, err := ssh.CheckStored("deploy", []string{"nas.example:0"}, sshtest.PEM(t, priv, "")); err == nil {
		t.Error("stored a key for a host that is no endpoint")
	}
}
