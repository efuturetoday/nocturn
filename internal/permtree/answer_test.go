package permtree_test

import (
	"errors"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

func TestRuleFor(t *testing.T) {
	nodes := append(homelab(), permtree.Node{ID: "mcp/proxmox/stop_vm"}, permtree.Node{ID: "builtin/notes", Target: permtree.Glob})
	rules := append(homelabRules(),
		permtree.Rule{Node: "builtin/http_read", Target: "evil.example", Holder: permtree.Chat, Cell: permtree.Off, Source: permtree.SourceOwner},
		permtree.Rule{Node: "builtin/http_read", Target: "nas.home.example", Holder: permtree.Agent("x"), Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
		permtree.Rule{Node: "mcp/proxmox", Holder: permtree.Chat, Cell: permtree.Ask, Locked: true, Source: permtree.SourceOwner},
	)
	tree := mustTree(t, nodes, rules, homelabDefaults())
	const while = 2 * time.Hour
	c1 := permtree.InChat("c1")

	tests := []struct {
		name    string
		q       permtree.Question
		a       permtree.Answer
		want    permtree.Rule
		stored  bool
		wantErr error // nil with fails set: any error
		fails   bool
	}{
		{name: "once remembers nothing", q: permtree.Question{c1, "builtin/http_read", "github.com"}, a: permtree.Answer{Choice: permtree.Once}},
		{name: "once for an agent", q: permtree.Question{permtree.Agent("backup"), "builtin/http_read", "immich.app"}, a: permtree.Answer{Choice: permtree.Once}},
		{name: "once on a locked node", q: permtree.Question{c1, "mcp/proxmox/delete_vm", ""}, a: permtree.Answer{Choice: permtree.Once}},
		{
			name: "for a while is the chat's own, timed", q: permtree.Question{c1, "builtin/http_read", "immich.app"}, a: permtree.Answer{Choice: permtree.ForAWhile},
			want:   permtree.Rule{Node: "builtin/http_read", Target: "immich.app", Holder: c1, Cell: permtree.Allow, Until: t0.Add(while), Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "always is chat's", q: permtree.Question{c1, "builtin/http_read", "immich.app"}, a: permtree.Answer{Choice: permtree.Always},
			want:   permtree.Rule{Node: "builtin/http_read", Target: "immich.app", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "a host widens to its domain", q: permtree.Question{c1, "builtin/http_read", "api.immich.app"}, a: permtree.Answer{Choice: permtree.Always, Widen: "*.immich.app"},
			want:   permtree.Rule{Node: "builtin/http_read", Target: "*.immich.app", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "an address widens to its domain", q: permtree.Question{c1, "builtin/mail_send", "chef@firma.de"}, a: permtree.Answer{Choice: permtree.Always, Widen: "*@firma.de"},
			want:   permtree.Rule{Node: "builtin/mail_send", Target: "*@firma.de", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "a path widens to its folder", q: permtree.Question{c1, "builtin/file_write", "notes/todo.md"}, a: permtree.Answer{Choice: permtree.ForAWhile, Widen: "notes/*"},
			want:   permtree.Rule{Node: "builtin/file_write", Target: "notes/*", Holder: c1, Cell: permtree.Allow, Until: t0.Add(while), Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "a tool without targets", q: permtree.Question{c1, "mcp/portainer/deploy_stack", ""}, a: permtree.Answer{Choice: permtree.ForAWhile},
			want:   permtree.Rule{Node: "mcp/portainer/deploy_stack", Holder: c1, Cell: permtree.Allow, Until: t0.Add(while), Source: permtree.AnsweredIn("c1")},
			stored: true,
		},
		{
			name: "a secret", q: permtree.Question{c1, "secret/portainer-api", ""}, a: permtree.Answer{Choice: permtree.Always},
			want:   permtree.Rule{Node: "secret/portainer-api", Holder: permtree.Chat, Cell: permtree.Allow, Source: permtree.AnsweredIn("c1")},
			stored: true,
		},

		{name: "a widening the type does not offer", q: permtree.Question{c1, "builtin/http_read", "api.immich.app"}, a: permtree.Answer{Choice: permtree.Always, Widen: "*"}, fails: true},
		{name: "a widening of another target", q: permtree.Question{c1, "builtin/http_read", "api.immich.app"}, a: permtree.Answer{Choice: permtree.Always, Widen: "*.home.example"}, fails: true},
		{name: "a glob offers no widening", q: permtree.Question{c1, "builtin/notes", "a"}, a: permtree.Answer{Choice: permtree.Always, Widen: "*"}, fails: true},
		{name: "a target that is a pattern", q: permtree.Question{c1, "builtin/http_read", "*"}, a: permtree.Answer{Choice: permtree.Always}, fails: true},
		{name: "an address pattern", q: permtree.Question{c1, "builtin/mail_send", "*@firma.de"}, a: permtree.Answer{Choice: permtree.Always}, fails: true},
		{name: "a mapped tool without a target", q: permtree.Question{c1, "builtin/http_read", ""}, a: permtree.Answer{Choice: permtree.Always}, fails: true},
		{name: "a target on a tool without a mapping", q: permtree.Question{c1, "mcp/portainer/deploy_stack", "x"}, a: permtree.Answer{Choice: permtree.Always}, fails: true},
		{name: "no choice", q: permtree.Question{c1, "builtin/http_read", "immich.app"}, fails: true},
		{name: "an unknown node", q: permtree.Question{c1, "builtin/exec", ""}, a: permtree.Answer{Choice: permtree.Always}, fails: true},
		{name: "an unknown holder", q: permtree.Question{"bob", "builtin/time_now", ""}, a: permtree.Answer{Choice: permtree.Always}, fails: true},

		{name: "an agent never gets Allow from an answer", q: permtree.Question{permtree.Agent("backup"), "builtin/http_read", "immich.app"}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrNotChat},
		{name: "nor for a while", q: permtree.Question{permtree.Agent("backup"), "builtin/http_read", "immich.app"}, a: permtree.Answer{Choice: permtree.ForAWhile}, wantErr: permtree.ErrNotChat},
		{name: "voice is not a chat", q: permtree.Question{permtree.Voice, "plugin/weather/forecast", ""}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrNotChat},
		{name: "a remote device is not a chat", q: permtree.Question{permtree.Remote("claude"), "mcp/portainer/deploy_stack", ""}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrNotChat},
		{name: "an answer names its chat", q: permtree.Question{permtree.Chat, "mcp/portainer/deploy_stack", ""}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrNotChat},
		{name: "a locked node refuses Allow", q: permtree.Question{c1, "mcp/proxmox/delete_vm", ""}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrLocked},
		{name: "a lock reaches down", q: permtree.Question{c1, "mcp/proxmox/stop_vm", ""}, a: permtree.Answer{Choice: permtree.ForAWhile}, wantErr: permtree.ErrLocked},
		{name: "a lock on a pattern, whoever's", q: permtree.Question{c1, "builtin/http_read", "nas.home.example"}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrLocked},
		{name: "an answer cannot lift Off", q: permtree.Question{c1, "builtin/http_read", "evil.example"}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrOff},
		{name: "nor where nothing was set", q: permtree.Question{c1, "builtin/http_write", "github.com"}, a: permtree.Answer{Choice: permtree.Always}, wantErr: permtree.ErrOff},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, stored, err := tree.RuleFor(tt.q, tt.a, t0, while)
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			case tt.fails:
				if err == nil {
					t.Fatalf("RuleFor accepted it: %+v", got)
				}
			case err != nil:
				t.Fatalf("err = %v", err)
			}
			if stored != tt.stored || got != tt.want {
				t.Errorf("RuleFor = %+v, %v; want %+v, %v", got, stored, tt.want, tt.stored)
			}
		})
	}
}

func TestRuleForNeedsAWhile(t *testing.T) {
	tree := mustTree(t, homelab(), homelabRules(), homelabDefaults())
	if _, _, err := tree.RuleFor(permtree.Question{permtree.InChat("c1"), "builtin/http_read", "immich.app"}, permtree.Answer{Choice: permtree.ForAWhile}, t0, 0); err == nil {
		t.Error("a while of nothing was accepted")
	}
}

// An answer's rule, stored, decides the next call, and only for whom it says.
func TestAnswerThenDecide(t *testing.T) {
	tree := mustTree(t, homelab(), homelabRules(), homelabDefaults())
	q := permtree.Question{permtree.InChat("c1"), "builtin/http_read", "api.immich.app"}
	r, _, err := tree.RuleFor(q, permtree.Answer{Choice: permtree.ForAWhile, Widen: "*.immich.app"}, t0, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	next := mustTree(t, homelab(), append(homelabRules(), r), homelabDefaults())
	for _, tt := range []struct {
		holder permtree.Holder
		at     time.Time
		want   permtree.Cell
	}{
		{permtree.InChat("c1"), t0.Add(time.Minute), permtree.Allow},
		{permtree.InChat("c2"), t0.Add(time.Minute), permtree.Ask},
		{permtree.Chat, t0.Add(time.Minute), permtree.Ask},
		{permtree.InChat("c1"), t0.Add(time.Hour), permtree.Ask},
	} {
		if got := next.Decide(tt.holder, "builtin/http_read", []string{"cdn.immich.app"}, tt.at); got != tt.want {
			t.Errorf("Decide(%s at %s) = %s, want %s", tt.holder, tt.at.Sub(t0), got, tt.want)
		}
	}
}
