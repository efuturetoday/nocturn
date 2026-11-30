package permtree_test

import (
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/internal/permtree"
)

// An extension's own code is a column of its own: installing the extension sets it, the owner may
// change it, and no answer on a phone ever does.
func TestExtensionHolder(t *testing.T) {
	ext := permtree.Extension("weather")
	if err := ext.Validate(); err != nil {
		t.Fatalf("Extension holder refused: %v", err)
	}
	if err := permtree.Extension("").Validate(); err == nil {
		t.Fatal("an extension holder without a name was accepted")
	}
	cases := []struct {
		name    string
		source  permtree.Source
		wantErr bool
	}{
		{"installing it", permtree.InstalledWith("weather"), false},
		{"the owner", permtree.SourceOwner, false},
		{"an answer", permtree.AnsweredIn("c1"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := permtree.Rule{Node: "secret/weather-key", Holder: ext, Cell: permtree.Allow, Source: tc.source}
			if err := r.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

// A widget and a watch are columns of their own that start with nothing: no default reaches them, and
// no answer ever sets a cell there; only the owner (accepting their request) does.
func TestStandingHolders(t *testing.T) {
	for _, h := range []permtree.Holder{permtree.Widget("fuel"), permtree.Watch("parcel")} {
		t.Run(string(h), func(t *testing.T) {
			if err := h.Validate(); err != nil {
				t.Fatalf("holder refused: %v", err)
			}
			owner := permtree.Rule{Node: "builtin/http_read", Target: "api.example.com", Holder: h, Cell: permtree.Allow, Source: permtree.SourceOwner}
			if err := owner.Validate(); err != nil {
				t.Fatalf("the owner's rule refused: %v", err)
			}
			for _, c := range []permtree.Cell{permtree.Allow, permtree.Ask, permtree.Off} {
				answer := permtree.Rule{Node: "builtin/http_read", Holder: h, Cell: c, Source: permtree.AnsweredIn("c1")}
				if err := answer.Validate(); err == nil {
					t.Fatalf("an answer set %s for %s", c, h)
				}
			}
			tree, err := permtree.New([]permtree.Node{{ID: "builtin/time_now"}}, nil, permtree.Table{
				{Node: "builtin/time_now", Chat: permtree.Allow, Agent: permtree.Allow, Remote: permtree.Allow, Voice: permtree.Allow},
			})
			if err != nil {
				t.Fatal(err)
			}
			if c := tree.Decide(h, "builtin/time_now", nil, time.Now()); c != permtree.Off {
				t.Fatalf("a default reached %s: %s", h, c)
			}
			if _, _, err := tree.RuleFor(permtree.Question{Holder: h, Node: "builtin/time_now"}, permtree.Answer{Choice: permtree.Always}, time.Now(), time.Hour); err == nil {
				t.Fatal("an answer for a standing holder was remembered")
			}
		})
	}
	if err := permtree.Widget("").Validate(); err == nil {
		t.Fatal("a widget holder without a name was accepted")
	}
}

// A profile field is a node of its own, under the profile source.
func TestProfileNode(t *testing.T) {
	n := permtree.Node{ID: permtree.GroupProfile + "/places"}
	if err := n.Validate(); err != nil {
		t.Fatalf("profile node refused: %v", err)
	}
	tree, err := permtree.New([]permtree.Node{n}, []permtree.Rule{
		{Node: n.ID, Holder: permtree.Extension("weather"), Cell: permtree.Allow, Source: permtree.SourceOwner},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := tree.Decide(permtree.Extension("weather"), n.ID, nil, time.Now()); c != permtree.Allow {
		t.Fatalf("granted field = %s", c)
	}
	if c := tree.Decide(permtree.Extension("fuel"), n.ID, nil, time.Now()); c != permtree.Off {
		t.Fatalf("ungranted field = %s", c)
	}
}

// Every holder form has its kind, from the one register; a holder that is none of them has none.
func TestHolderKind(t *testing.T) {
	tests := []struct {
		holder permtree.Holder
		want   permtree.HolderKind
	}{
		{permtree.Chat, permtree.KindChat},
		{permtree.InChat("c1"), permtree.KindChat},
		{permtree.Voice, permtree.KindVoice},
		{permtree.Agent("backup"), permtree.KindAgent},
		{permtree.Remote("dv-1"), permtree.KindRemote},
		{permtree.Extension("weather"), permtree.KindExtension},
		{permtree.Widget("fuel"), permtree.KindWidget},
		{permtree.Widget("fuel-prices/cheapest"), permtree.KindWidget},
		{permtree.Watch("parcel"), permtree.KindWatch},
		{"voice:x", ""},
		{"agent:", ""},
		{"robot:r2", ""},
	}
	for _, tt := range tests {
		if got := tt.holder.Kind(); got != tt.want {
			t.Errorf("%q.Kind() = %q, want %q", tt.holder, got, tt.want)
		}
		if err := tt.holder.Validate(); (err == nil) != (tt.want != "") {
			t.Errorf("%q.Validate() = %v", tt.holder, err)
		}
	}
	if got := len(permtree.HolderKinds()); got != 7 {
		t.Errorf("HolderKinds() has %d kinds, want 7", got)
	}
}
