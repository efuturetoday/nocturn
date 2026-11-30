package agentkit

import (
	"context"
	"slices"
	"testing"
)

func testSkills(t *testing.T, skills ...Skill) SkillSet {
	t.Helper()
	set, err := NewSkillSet(skills...)
	if err != nil {
		t.Fatalf("NewSkillSet: %v", err)
	}
	return set
}

func TestTurnView_SystemPrompt(t *testing.T) {
	pdf := testSkills(t, Skill{Name: "pdf", Description: "handle pdfs", Body: "b"})
	catalog := "Available skills — call skill_load with a name to load one's full instructions:\n- pdf: handle pdfs"
	tests := []struct {
		name string
		view turnView
		want string
	}{
		{"nothing", turnView{}, ""},
		{"system only, trimmed", turnView{system: "  be brief \n"}, "be brief"},
		{"skills only", turnView{skills: pdf}, catalog},
		{"system then skills", turnView{system: "be brief", skills: pdf}, "be brief\n\n" + catalog},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.view.systemPrompt(); got != tt.want {
				t.Fatalf("systemPrompt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSkillsCatalog_SortedByName(t *testing.T) {
	set := testSkills(t,
		Skill{Name: "zip", Description: "pack files", Body: "z"},
		Skill{Name: "csv", Description: "read tables", Body: "c"},
	)
	want := "Available skills — call skill_load with a name to load one's full instructions:\n" +
		"- csv: read tables\n- zip: pack files\n"
	if got := skillsCatalog(set); got != want {
		t.Fatalf("skillsCatalog = %q, want %q", got, want)
	}
}

func TestTurnView_Conversation(t *testing.T) {
	history := []Message{{Role: RoleUser, Content: "q"}}
	tests := []struct {
		name  string
		view  turnView
		roles []Role
	}{
		{"no prompt sends only the history", turnView{}, []Role{RoleUser}},
		{"a prompt goes in front", turnView{system: "sys"}, []Role{RoleSystem, RoleUser}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conv := tt.view.conversation(history)
			roles := make([]Role, len(conv))
			for i, m := range conv {
				roles[i] = m.Role
			}
			if !slices.Equal(roles, tt.roles) {
				t.Fatalf("roles = %v, want %v", roles, tt.roles)
			}
		})
	}
}

func TestConfig_View(t *testing.T) {
	echo := funcTool{spec: ToolSpec{Name: "echo"}, fn: func(context.Context, string) (string, error) { return "", nil }}
	tools := ToolSet{"echo": echo}
	skills := testSkills(t, Skill{Name: "pdf", Description: "handle pdfs", Body: "b"})
	tests := []struct {
		name      string
		cfg       config
		wantTools []string
		wantSys   string
	}{
		{"nothing configured", config{}, nil, ""},
		{"tools and system as given", config{
			toolsFn:  func() ToolSet { return tools },
			systemFn: func() string { return "sys" },
		}, []string{"echo"}, "sys"},
		{"skills add skill_load", config{
			toolsFn:  func() ToolSet { return tools },
			skillsFn: func() SkillSet { return skills },
		}, []string{"echo", "skill_load"}, ""},
		{"skills without tools", config{
			skillsFn: func() SkillSet { return skills },
		}, []string{"skill_load"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := tt.cfg.view()
			var names []string
			for _, s := range v.tools.Specs() {
				names = append(names, s.Name)
			}
			if !slices.Equal(names, tt.wantTools) {
				t.Fatalf("tools = %v, want %v", names, tt.wantTools)
			}
			if v.system != tt.wantSys {
				t.Fatalf("system = %q, want %q", v.system, tt.wantSys)
			}
		})
	}
	if _, leaked := tools["skill_load"]; leaked {
		t.Fatal("skill_load was merged into the consumer's own ToolSet")
	}
}
