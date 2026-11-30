package kinds_test

import (
	"reflect"
	"testing"

	"github.com/efuturetoday/nocturn/internal/kinds"
)

func registry(t *testing.T, specs ...kinds.Spec) *kinds.Registry {
	t.Helper()
	r, err := kinds.New(specs...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNew_RefusesInvalidSpecs(t *testing.T) {
	ok := kinds.Spec{Kind: "net", Attended: kinds.Ask, Unattended: kinds.Ask}
	for name, specs := range map[string][]kinds.Spec{
		"empty kind":         {{Attended: kinds.Allow, Unattended: kinds.Allow}},
		"no attended rule":   {{Kind: "x", Unattended: kinds.Allow}},
		"no unattended rule": {{Kind: "x", Attended: kinds.Allow}},
		"out of range rule":  {{Kind: "x", Attended: kinds.Rule(9), Unattended: kinds.Allow}},
		"registered twice":   {ok, ok},
		"twice among others": {ok, {Kind: "file", Attended: kinds.Ask, Unattended: kinds.Ask}, ok},
	} {
		if _, err := kinds.New(specs...); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
}

func TestKinds_SortedAndLookup(t *testing.T) {
	r := registry(t,
		kinds.Spec{Kind: "net", Attended: kinds.Ask, Unattended: kinds.Ask},
		kinds.Spec{Kind: "file", Attended: kinds.Ask, Unattended: kinds.Ask},
		kinds.Spec{Kind: "memory", Attended: kinds.Allow, Unattended: kinds.Ask},
	)
	if got, want := r.Kinds(), []string{"file", "memory", "net"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Kinds() = %v, want %v", got, want)
	}
	if s, ok := r.Spec("memory"); !ok || s.Unattended != kinds.Ask {
		t.Errorf("Spec(memory) = %+v, %v", s, ok)
	}
	if _, ok := r.Spec("nope"); ok {
		t.Error("Spec(nope) found")
	}
}

func TestRuleString(t *testing.T) {
	if kinds.Allow.String() != "allow" || kinds.Ask.String() != "ask" || kinds.Rule(0).String() != "Rule(0)" {
		t.Error("Rule.String")
	}
}
