package hitl

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Detail is what a workspace knows of an ask and the gate does not say: who it is for, which secret
// it is about, whether the owner locked the place so that no answer can allow it, and how long "for a
// while" lasts there. The workspace's approver puts it on the ctx (WithDetail) before the broker is
// asked; a broker without one presents the action alone.
type Detail struct {
	// Ws is the workspace the ask belongs to.
	Ws string
	// Holder is the column of the permission tree the call is decided in: "chat:<id>", "agent:<name>",
	// "remote:<device>", "voice".
	Holder string
	// Device is the name of the device the asking session runs on — which satellite, which room —
	// when it runs on one; empty for a chat or an agent run. It is not a column of the tree: every
	// spoken session is decided in "voice", and this only says where the ask came from.
	Device string
	// Secret is the alias of the secret the call would send, when the ask is about one.
	Secret string
	// Locked says the place is locked to ask: the only answer on offer is once.
	Locked bool
	// While is how long a "for a while" answer holds, 0 when none is offered.
	While time.Duration
	// Cost is what the call is estimated to cost, in US dollars, from the owner's own price (WithCost);
	// 0 when nobody said.
	Cost float64
}

type detailKey struct{}
type costKey struct{}

// WithCost is ctx carrying what the call about to be asked is estimated to cost, in US dollars: a tool
// that pays a provider says it before it checks the gate, and the workspace's approver puts it into
// the Detail. The estimate is the host's (the owner's price, times what is asked for), never words of
// the model's.
func WithCost(ctx context.Context, usd float64) context.Context {
	return context.WithValue(ctx, costKey{}, usd)
}

// CostOf is the estimate WithCost put on ctx, 0 when none.
func CostOf(ctx context.Context) float64 {
	usd, _ := ctx.Value(costKey{}).(float64)
	return usd
}

// WithDetail is ctx carrying d for the broker to present beside the action.
func WithDetail(ctx context.Context, d Detail) context.Context {
	return context.WithValue(ctx, detailKey{}, d)
}

func detailOf(ctx context.Context) Detail {
	d, _ := ctx.Value(detailKey{}).(Detail)
	return d
}

// Limits of a summary of a call's arguments: each value, and the whole line.
const (
	summaryValue = 80
	summaryTotal = 240
)

// Summarize is a short, single-line rendering of a tool call's arguments for an approval: the keys
// in order, each with its value cut to a few words ("url=https://api.example.com/x method=GET").
//
// The arguments are what the model wrote, so this is data about an ask and never the ask: a device
// shows it as data, apart from the structure the gate gave. Control characters become spaces and the
// text is cut, so it cannot be many lines of instructions; whatever is not a JSON object is cut the
// same way and shown as it came.
func Summarize(args string) string {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(args), &obj); err != nil {
		return clip(oneLine(args), summaryTotal)
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		var v any
		var text string
		if err := json.Unmarshal(obj[k], &v); err == nil {
			if s, ok := v.(string); ok {
				text = s
			} else {
				text = string(obj[k])
			}
		}
		parts = append(parts, clip(oneLine(k), summaryValue)+"="+clip(oneLine(text), summaryValue))
	}
	return clip(strings.Join(parts, " "), summaryTotal)
}

// oneLine turns every run of whitespace and control characters into one space.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// clip cuts s to n runes, ending in an ellipsis when it cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
