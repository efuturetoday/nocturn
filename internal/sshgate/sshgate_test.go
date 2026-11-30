package sshgate_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/sshgate"
)

func TestParse_Words(t *testing.T) {
	for line, want := range map[string]sshgate.Argv{
		"uptime":                          {"uptime"},
		"docker ps -a":                    {"docker", "ps", "-a"},
		"  docker   ps  ":                 {"docker", "ps"},
		"echo 'a b' \"c d\"":              {"echo", "a b", "c d"},
		`echo it\'s`:                      {"echo", "it's"},
		`echo "say \"hi\" \$HOME"`:        {"echo", `say "hi" $HOME`},
		"echo ''":                         {"echo", ""},
		"echo a'b'\"c\"d":                 {"echo", "abcd"},
		"docker ps --format '{{.Names}}'": {"docker", "ps", "--format", "{{.Names}}"},
		"echo ';' '&&' '|' '$(id)'":       {"echo", ";", "&&", "|", "$(id)"},
		`echo \; \| \*`:                   {"echo", ";", "|", "*"},
		"ls -la /var/log/nginx":           {"ls", "-la", "/var/log/nginx"},
		"systemctl status nginx.service":  {"systemctl", "status", "nginx.service"},
		"KEY=v env":                       {"KEY=v", "env"},
		"grüß gott":                       {"grüß", "gott"},
	} {
		got, err := sshgate.Parse(line)
		if err != nil {
			t.Errorf("Parse(%q): %v", line, err)
			continue
		}
		if !slices.Equal(got, want) {
			t.Errorf("Parse(%q) = %q, want %q", line, got, want)
		}
	}
}

// Every way a shell would run more than one plain command, or anything but the words written, is
// refused before a rule is even asked.
func TestParse_RefusesWhatAShellWouldInterpret(t *testing.T) {
	for _, line := range []string{
		"docker ps; rm -rf /",
		"docker ps;rm -rf /",
		"docker ps && rm -rf /",
		"docker ps & rm -rf /",
		"docker ps || rm -rf /",
		"docker ps | sh",
		"docker ps > /etc/passwd",
		"docker ps < /dev/zero",
		"docker ps 2>&1",
		"docker ps $(rm -rf /)",
		"docker ps `rm -rf /`",
		"docker ps \"$(rm -rf /)\"",
		"docker ps \"`id`\"",
		"docker ps $HOME",
		"docker ps ${IFS}rm",
		"docker ps\nrm -rf /",
		"docker ps\rrm -rf /",
		"docker ps\x00rm",
		"docker\tps",
		"docker ps rm -rf /",
		"docker ps\u0085rm",
		"(rm -rf /)",
		"{ rm -rf /; }",
		"docker ps *",
		"ls /etc/*.conf",
		"ls ?",
		"ls [ab]",
		"cat ~/.ssh/id_rsa",
		"docker ps # comment",
		"! docker ps",
		"echo 'never closed",
		"echo \"never closed",
		"echo trailing\\",
		"",
		"   ",
		"'' ps",
		"\xff\xfe",
		strings.Repeat("a", 9000),
		// A backslash in a word, however it got there: fish reads \' inside single quotes as an
		// escape, so a word a\';reboot;# would run reboot behind Wire's quotes.
		`echo "a\\';reboot;#"`,
		`echo 'a\'`,
		`echo \\`,
		`echo "\\"`,
		`echo "\x"`,
	} {
		if argv, err := sshgate.Parse(line); err == nil {
			t.Errorf("Parse(%q) = %q, want a refusal", line, argv)
		} else if !errors.Is(err, sshgate.ErrCommand) {
			t.Errorf("Parse(%q): %v does not wrap ErrCommand", line, err)
		}
	}
}

// The refusal of a backslash says how to quote instead.
func TestParse_ABackslashSaysHowToQuote(t *testing.T) {
	_, err := sshgate.Parse(`grep "a\\.b" log`)
	if err == nil || !strings.Contains(err.Error(), "backslash") || !strings.Contains(err.Error(), "single quotes") {
		t.Errorf("Parse: %v", err)
	}
}

func TestArgv_CanonicalFormReadsBack(t *testing.T) {
	for _, argv := range []sshgate.Argv{
		{"docker", "ps", "-a"},
		{"echo", "it's", "a b", "", "$(id)", ";", "*", `"`},
		{"sh", "-c", "docker ps | grep web; echo done"},
		{"grüß"},
	} {
		s := argv.String()
		back, err := sshgate.Parse(s)
		if err != nil || !slices.Equal(back, argv) {
			t.Errorf("Parse(%q) = %q, %v; want %q", s, back, err, argv)
		}
		w := argv.Wire()
		back, err = sshgate.Parse(w)
		if err != nil || !slices.Equal(back, argv) {
			t.Errorf("Parse(Wire %q) = %q, %v; want %q", w, back, err, argv)
		}
	}
	if got := (sshgate.Argv{"docker", "ps", "a b"}).String(); got != "docker ps 'a b'" {
		t.Errorf("String = %q", got)
	}
	if got := (sshgate.Argv{"KEY=v", "it's"}).Wire(); got != `'KEY=v' 'it'\''s'` {
		t.Errorf("Wire = %q", got)
	}
}

func TestParseEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"fw.example":            "fw.example",
		"FW.Example.":           "fw.example",
		"admin@fw.example":      "admin@fw.example",
		"admin@fw.example:22":   "admin@fw.example",
		"admin@fw.example:2222": "admin@fw.example:2222",
		"10.0.0.1":              "10.0.0.1",
	} {
		e, err := sshgate.ParseEndpoint(in)
		if err != nil || e.String() != want {
			t.Errorf("ParseEndpoint(%q) = %q, %v; want %q", in, e, err, want)
		}
	}
	for _, in := range []string{"", "@fw", "-x@fw", "fw:0", "fw:99999", "fw:22x", "fw:022", "f w", "fw/x", "[::1]", "a..b", "*.example", "fw;id"} {
		if e, err := sshgate.ParseEndpoint(in); err == nil {
			t.Errorf("ParseEndpoint(%q) = %q, want a refusal", in, e)
		}
	}
	if e, _ := sshgate.ParseEndpoint("fw.example:2222"); e.Dial() != "fw.example:2222" || e.Address() != "fw.example:2222" {
		t.Errorf("endpoint with a port: %+v", e)
	}
	if e, _ := sshgate.ParseEndpoint("fw.example"); e.Dial() != "fw.example:22" || e.Address() != "fw.example" {
		t.Errorf("endpoint without a port: %+v", e)
	}
}

func target(t *testing.T, endpoint, command string) string {
	t.Helper()
	e, err := sshgate.ParseEndpoint(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	argv, err := sshgate.Parse(command)
	if err != nil {
		t.Fatal(err)
	}
	return sshgate.Target(e, argv)
}

func TestMatch(t *testing.T) {
	fw := func(cmd string) string { return target(t, "admin@fw.home.example", cmd) }
	cases := []struct {
		pattern, target string
		want            bool
	}{
		{"*", fw("rm -rf /"), true},
		{"fw.home.example *", fw("rm -rf /"), true},
		{"fw.home.example *", target(t, "admin@nas.home.example", "uptime"), false},
		{"*.home.example *", fw("uptime"), true},
		{"*.home.example *", target(t, "admin@home.example", "uptime"), true},
		{"* uptime", fw("uptime"), true},
		{"admin@fw.home.example uptime", fw("uptime"), true},
		{"root@fw.home.example uptime", fw("uptime"), false},
		{"*@fw.home.example uptime", fw("uptime"), true},
		{"fw.home.example uptime", target(t, "admin@fw.home.example:2222", "uptime"), false},
		{"fw.home.example:2222 uptime", target(t, "admin@fw.home.example:2222", "uptime"), true},

		{"fw.home.example docker ps *", fw("docker ps"), true},
		{"fw.home.example docker ps *", fw("docker ps -a"), true},
		{"fw.home.example docker ps *", fw("docker ps -a --format '{{.Names}}'"), true},
		{"fw.home.example docker ps *", fw("docker rm -f web"), false},
		{"fw.home.example docker ps *", fw("docker psx"), false},
		{"fw.home.example docker ps*", fw("docker psx"), true},
		{"fw.home.example docker ps*", fw("docker ps -a"), false},
		// A separator that is an argument stays an argument: no second command runs behind it.
		{"fw.home.example docker ps *", fw("docker ps ';' rm -rf /"), true},
		{"fw.home.example docker ps", fw("docker ps -a"), false},
		{"fw.home.example docker ps", fw("docker ps"), true},

		{"fw.home.example systemctl status *", fw("systemctl status nginx"), true},
		{"fw.home.example systemctl status *", fw("systemctl stop nginx"), false},
		{"fw.home.example systemctl status * --no-pager", fw("systemctl status nginx --no-pager"), true},
		{"fw.home.example systemctl status * --no-pager", fw("systemctl status nginx --no-pager -l"), false},
		{"fw.home.example systemctl * nginx", fw("systemctl restart nginx"), true},

		{"fw.home.example journalctl -u nginx*", fw("journalctl -u nginx.service"), true},
		{"fw.home.example journalctl -u ngin?", fw("journalctl -u nginx"), true},
		{"fw.home.example journalctl -u ngin?", fw("journalctl -u nginxx"), false},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/syslog"), true},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/nginx/access.log"), false},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/../../etc/shadow"), false},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/.."), false},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/.hidden"), false},
		{"fw.home.example cat /var/log/*", fw("cat /var/log/syslog /etc/shadow"), false},
		{"fw.home.example cat /var/log/*.log", fw("cat /var/log/a.log"), true},
		{"fw.home.example cat /var/log/*.log", fw("cat /var/log/a.log.gz"), false},
		// A quoted * in a pattern is a literal star.
		{"fw.home.example echo '*'", fw("echo '*'"), true},
		{"fw.home.example echo '*'", fw("echo hello"), false},
		// sh -c is a command of its own.
		{"fw.home.example docker ps *", fw("sh -c 'docker ps; rm -rf /'"), false},
		{"fw.home.example sh -c *", fw("sh -c 'docker ps | grep web'"), true},

		// Malformed patterns and targets cover nothing.
		{"fw.home.example", fw("uptime"), false},
		{"fw.home.example ", fw("uptime"), false},
		{"fw.home.example docker ps; rm *", fw("docker ps"), false},
		{"fw.home.example uptime", "fw.home.example uptime", false}, // a target without a user
		{"fw.home.example uptime", "admin@fw.home.example uptime; id", false},
		{"fw.home.example uptime", "", false},
		{"*", "", false},
	}
	for _, c := range cases {
		if got := sshgate.Match(c.pattern, c.target); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.target, got, c.want)
		}
	}
}

// A wildcard is linear, not exponential, whatever a pattern holds.
func TestMatch_NoBlowUp(t *testing.T) {
	p := "fw.home.example echo " + strings.Repeat("*a", 200) + "b"
	tg := target(t, "admin@fw.home.example", "echo "+strings.Repeat("a", 4000))
	if sshgate.Match(p, tg) {
		t.Error("matched")
	}
}

func TestValidatePattern(t *testing.T) {
	for _, p := range []string{"*", "fw.home.example *", "admin@*.home.example docker ps *", "fw.home.example:2222 uptime", "* uptime", "*@fw.x systemctl status *"} {
		if err := sshgate.ValidatePattern(p); err != nil {
			t.Errorf("ValidatePattern(%q): %v", p, err)
		}
	}
	for _, p := range []string{"", "fw.home.example", "fw.home.example ", "*.com *", "fw.*.cc *", "*:2222 *", "fw:x *", "-u@fw *", "fw docker ps; id", "fw $(id)", "fw ls [ab]", "fw\nuptime"} {
		if err := sshgate.ValidatePattern(p); err == nil {
			t.Errorf("ValidatePattern(%q) succeeded", p)
		}
	}
}

func TestSuggest(t *testing.T) {
	got := sshgate.Suggest(target(t, "admin@fw.home.example", "docker ps -a"))
	want := []string{"admin@fw.home.example docker ps *", "admin@*.home.example docker ps -a"}
	if !slices.Equal(got, want) {
		t.Errorf("Suggest = %q, want %q", got, want)
	}
	if got := sshgate.Suggest(target(t, "admin@fw:2222", "uptime")); len(got) != 0 {
		t.Errorf("a one-word command on a bare host widens to %q", got)
	}
	tg := target(t, "admin@fw.home.example", "systemctl status nginx")
	for _, w := range sshgate.Suggest(tg) {
		if strings.HasSuffix(w, " *") && strings.Count(w, " ") < 2 {
			t.Errorf("a widening covers every command: %q", w)
		}
		if !sshgate.Match(w, tg) {
			t.Errorf("widening %q does not cover %q", w, tg)
		}
	}
}

// A command whose first words name a runner is never widened: its arguments are a command, a
// script or code of their own, so "sh -c *" or "python3 *" would allow everything. The exact command
// may still go to the parent domain's hosts.
func TestSuggest_ARunnerKeepsItsExactWords(t *testing.T) {
	for _, command := range []string{
		"sh -c ls",
		"/bin/sh -c 'docker ps'",
		"bash x.sh",
		"bash -c uptime",
		"python3 -c 'print(1)'",
		"/usr/bin/python3.12 x.py",
		"env FOO=1 ls",
		"sudo sh -c reboot",
		"sudo systemctl restart nginx",
		"xargs rm",
		"node x.js",
		"perl -e 1",
		"ruby x.rb",
		"php8.2 x.php",
		"lua5.4 x.lua",
		"deno run x.ts",
		"bun x.ts",
		"find / -name x",
		"nohup ./backup",
		"docker exec web sh",
		"docker compose exec web sh",
		"kubectl exec pod -- sh",
		"git -c alias.x=y x",
		"docker ps",
	} {
		tg := target(t, "admin@fw.home.example", command)
		got := sshgate.Suggest(tg)
		for _, w := range got {
			if strings.HasSuffix(w, " *") {
				t.Errorf("Suggest(%q) offers %q", command, w)
			}
			if !sshgate.Match(w, tg) {
				t.Errorf("Suggest(%q): %q does not cover it", command, w)
			}
		}
		if len(got) != 1 {
			t.Errorf("Suggest(%q) = %q, want the exact command on the parent domain only", command, got)
		}
	}
	// What only looks like one still widens.
	for command, want := range map[string]string{
		"docker ps -a":                "admin@fw.home.example docker ps *",
		"systemctl status nginx":      "admin@fw.home.example systemctl status *",
		"journalctl -u nginx -n 50":   "admin@fw.home.example journalctl -u *",
		"shasum -a 256 /etc/hostname": "admin@fw.home.example shasum -a *",
	} {
		if got := sshgate.Suggest(target(t, "admin@fw.home.example", command)); !slices.Contains(got, want) {
			t.Errorf("Suggest(%q) = %q, want %q among them", command, got, want)
		}
	}
}

func TestHostKeyTarget(t *testing.T) {
	if got := sshgate.HostKeyTarget("fw.example", "ssh-ed25519", "SHA256:abc"); got != "fw.example ssh-ed25519 SHA256:abc" {
		t.Errorf("HostKeyTarget = %q", got)
	}
}
