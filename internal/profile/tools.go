package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
)

// The tool names.
const (
	GetTool = "profile_get"
	SetTool = "profile_set"
)

// Tools are profile_get (decided by its name, allowed in a chat) and profile_set (Kind, its target the
// field, asking by default).
func (s *Store) Tools() ([]agentkit.Tool, error) {
	fields := make([]string, len(Fields))
	for i, f := range Fields {
		fields[i] = string(f)
	}
	get, err := agentkit.NewTool(GetTool,
		"Read the household profile: named places (name, address, lat, lon), language, units, time zone. "+
			`Returns {"profile": …, "missing": [...]}. Ask the person for what is missing when a task needs it.`,
		func(context.Context, string) (string, error) {
			p := s.Get()
			b, err := json.Marshal(struct {
				Profile Profile  `json:"profile"`
				Missing []string `json:"missing"`
			}{p, p.Missing()})
			return string(b), err
		},
		agentkit.WithSchema(agentkit.Object()),
	)
	if err != nil {
		return nil, err
	}
	set, err := agentkit.NewTool(SetTool,
		"Change one field of the household profile; the person is asked first. "+
			`places: give "place" {name, address, lat?, lon?} to add or replace one by name, or "remove" with a name. `+
			`language (a tag such as de-DE), units (metric or imperial), timeZone (an IANA zone such as Europe/Berlin): give "value". `+
			"Propose values you remember, but only this tool writes them.",
		s.setTool,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("field", agentkit.String("The field to change").WithEnum(fields...)),
			agentkit.Prop("value", agentkit.String("The new value of language, units or timeZone")),
			agentkit.Prop("place", agentkit.Object(
				agentkit.Prop("name", agentkit.String("The place's name: home, work, gym …")),
				agentkit.Prop("address", agentkit.String("Its address, one line")),
				agentkit.Prop("lat", agentkit.Number("Latitude")),
				agentkit.Prop("lon", agentkit.Number("Longitude")),
			).Require("name")),
			agentkit.Prop("remove", agentkit.String("The name of a place to remove")),
		).Require("field")),
	)
	if err != nil {
		return nil, err
	}
	// profile_get only reads; profile_set changes the profile.
	return []agentkit.Tool{gate.WithReadOnly(get), set}, nil
}

func (s *Store) setTool(ctx context.Context, args string) (string, error) {
	var c Change
	if err := json.Unmarshal([]byte(args), &c); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if !Known(string(c.Field)) {
		return "", fmt.Errorf("unknown field %q", c.Field)
	}
	// Refused before asking: a person is asked about a change that can be made, never about one
	// that would fail anyway.
	if _, err := s.Get().Apply(c); err != nil {
		return "", err
	}
	if err := gate.Check(ctx, gate.Action{Kind: Kind, Target: string(c.Field)}); err != nil {
		return "", err
	}
	p, err := s.Change(c)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(struct {
		Profile Profile  `json:"profile"`
		Missing []string `json:"missing"`
	}{p, p.Missing()})
	return string(b), err
}

// PromptLine is what the system prompt says about the profile, for a holder that has its tools: what
// is missing, and that values are proposed and written only with the tool.
func PromptLine(p Profile) string {
	line := "The household profile (" + GetTool + ") holds places, language, units and time zone, which extensions are given. " +
		"When a task needs a value it lacks, ask for it; you may propose one you remember, but write it only with " +
		SetTool + ", never by assuming it."
	if m := p.Missing(); len(m) > 0 {
		line += " Missing now: " + strings.Join(m, ", ") + "."
	}
	return line
}
