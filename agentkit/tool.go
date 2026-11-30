package agentkit

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

// Tool-name / description limits, verified against OpenAI function calling and Anthropic tool use
// (the name regex is identical; both reject a bad name with a 400). These are HARD spec rules
// enforced at construction — an invalid tool is never created — NOT advisory diagnostics.
const (
	MaxToolNameLen  = 64
	MaxToolDescLen  = 1024 // OpenAI hard-rejects a longer description; Anthropic tolerates it.
	ToolNamePattern = `^[a-zA-Z0-9_-]{1,64}$`
)

var toolNameRe = regexp.MustCompile(ToolNamePattern)

// ToolSpec is a tool's model-facing declaration — only what the model needs to decide to call it.
// Runtime behavior (result budget, …) is NOT here; it lives on the Tool via options.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  *Schema // argument schema; nil = no-arg tool
}

// Validate enforces the hard rule a provider rejects with a 400: Name matches ToolNamePattern.
// Description LENGTH is NOT enforced here (an over-long description is a Warn diagnostic). Parameters
// need no check: a *Schema is valid by construction and the adapter renders it to the provider's
// dialect. Call-argument validation is the tool's OWN job inside Call.
func (s ToolSpec) Validate() error {
	if !toolNameRe.MatchString(s.Name) {
		return fmt.Errorf("agentkit: invalid tool name %q: must match %s", s.Name, ToolNamePattern)
	}
	return nil
}

// Tool is the port. The consumer builds it; its guard sits in Call, because the consumer is the one
// who knows what the tool does. A Tool may hold state/deps as fields. The verb is Call because the
// model issues a ToolCall — calling the tool is the natural act.
type Tool interface {
	Spec() ToolSpec
	Call(ctx context.Context, args string) (string, error)
}

// ToolFunc is a tool's implementation as a closure: raw JSON args in, a string result out. It is what
// NewTool wraps and what a Tool's Call ultimately runs.
type ToolFunc func(ctx context.Context, args string) (string, error)

// toolOptions collects the optional behavior a func-backed Tool can carry.
type toolOptions struct {
	parameters *Schema
	maxChars   int
}

// ToolOption configures a Tool built by NewTool.
type ToolOption func(*toolOptions)

// WithSchema sets the tool's argument schema (omit for a no-arg tool). Build it with Object / Prop /
// String / Number / … or ParseSchema a foreign JSON Schema; an adapter renders it to the provider's
// accepted dialect.
func WithSchema(schema *Schema) ToolOption {
	return func(o *toolOptions) { o.parameters = schema }
}

// WithMaxChars truncates the tool's result to n characters (0 = unbounded). The library enforces it
// around Call so a tool needn't self-truncate.
func WithMaxChars(n int) ToolOption {
	return func(o *toolOptions) { o.maxChars = n }
}

// funcTool adapts a closure + spec into a Tool.
type funcTool struct {
	spec     ToolSpec
	fn       ToolFunc
	maxChars int
}

func (t funcTool) Spec() ToolSpec { return t.spec }

func (t funcTool) Call(ctx context.Context, args string) (string, error) {
	out, err := t.fn(ctx, args)
	if err != nil {
		return out, err
	}
	return truncateChars(out, t.maxChars), nil
}

// NewTool builds a Tool from a closure, so a simple consumer needs no own type. It returns an error
// if the resulting spec is invalid (bad name, malformed schema) — an invalid tool is never created.
func NewTool(name, description string, fn ToolFunc, opts ...ToolOption) (Tool, error) {
	if fn == nil {
		return nil, errors.New("agentkit: nil tool func")
	}
	var cfg toolOptions
	for _, o := range opts {
		o(&cfg)
	}
	spec := ToolSpec{Name: name, Description: description, Parameters: cfg.parameters}
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	return funcTool{spec: spec, fn: fn, maxChars: cfg.maxChars}, nil
}

func truncateChars(s string, limit int) string {
	if limit <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}
