package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/kinds"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/turnctx"
)

// NotifyKind is the Kind of the notify tool. Its destination is the user, host-owned and never
// model-chosen, so there is no target to check: whether a holder may reach the user is its cell on
// the notify node of the permission tree.
const NotifyKind = "notify"

// NotifySpec registers NotifyKind: reaching the user is what the user asked the assistant for, so it
// runs free everywhere, spoken sessions included.
var NotifySpec = kinds.Spec{Kind: NotifyKind, Attended: kinds.Allow, Unattended: kinds.Allow, Voice: true}

// Notification is one proactive message to the user. Kind says which tool produced it (NotifyKind or
// reminders.Kind), Ws which workspace it came from, and ChatID the chat or agent run it originated in —
// together they let a device label it and open the conversation it came out of, instead of receiving
// an anonymous string. A reminder is rarely an end in itself ("remind me about the meeting" is
// usually followed by "what was it about"), so landing back in that chat is the useful destination.
// ChatID is empty when there is nothing to open. The model supplies only Title and Message.
type Notification struct {
	Ws   string
	Kind string
	// ItemID is the work item it is about, what a tap opens; empty for a plain notice.
	ItemID  string
	ChatID  string
	Title   string
	Message string
}

// Notifier reaches the user out of band — a phone push, or the terminal. A nil Notifier means the
// notify tool is not offered at all.
//
// Delivery is best-effort and must not block on the user: an implementation sends and returns, it
// never waits for an acknowledgement (that is what hitl is for). A non-nil error means the message
// reached NO device; it is not retryable here, and no implementation retries on its own — so a caller
// that cannot propagate it must log it rather than discard it. Reaching zero devices because none is
// registered is NOT an error (nothing failed), it simply returns nil.
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}

// notify is the proactive-notification tool group.
type notify struct {
	notifier Notifier
	scanner  *secret.Scanner
}

func (n notify) tool() (agentkit.Tool, error) {
	return agentkit.NewTool("notify",
		`Send a notification to the user out of band (e.g. a phone push). Returns {"sent":true}.`,
		n.send,
		agentkit.WithSchema(agentkit.Object(
			agentkit.Prop("message", agentkit.String("The notification message")),
			agentkit.Prop("title", agentkit.String("Optional title")),
		).Require("message")),
	)
}

func (n notify) send(ctx context.Context, args string) (string, error) {
	var a struct {
		Message string `json:"message"`
		Title   string `json:"title"`
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if a.Message == "" {
		return "", errors.New("missing required field: message")
	}
	// Egress: the text leaves the box to the user's device — block a smuggled vault secret before it
	// goes out.
	if n.scanner != nil {
		if err := n.scanner.ScanEgress(a.Title, a.Message); err != nil {
			return "", fmt.Errorf("egress blocked: %w", err)
		}
	}
	// turnctx.ChatID(ctx) is the chat this turn belongs to — carried so a tap on the push lands back here.
	if err := n.notifier.Notify(ctx, Notification{
		Kind: NotifyKind, ChatID: turnctx.ChatID(ctx), Title: a.Title, Message: a.Message,
	}); err != nil {
		return "", fmt.Errorf("notify: %w", err)
	}
	return `{"sent":true}`, nil
}
