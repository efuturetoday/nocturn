// Package devicepush reaches the household's paired phones with a push: the notify and remind tools'
// out-of-band sender (Notifier) and the approval broker's waker (Waker). It is an adapter: it joins
// the device registry (internal/auth), the push providers (internal/push: APNs for iOS, FCM for
// Android) and the two consumers' interfaces, none of which know each other.
//
// A push carries no authority. It is a wake, or a message the user already agreed to receive; an
// approval is always answered over the authenticated WebSocket the push makes the app open.
package devicepush

import (
	"context"
	"errors"
	"log/slog"
	"sort"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/push"
	"github.com/efuturetoday/nocturn/internal/tools"
)

// Platforms a device registers with, and so the provider that reaches it.
const (
	IOS     = "ios"
	Android = "android"
)

// Devices lists where a push can go. *auth.Store satisfies it.
type Devices interface {
	PushTargets() []auth.PushTarget
}

var _ Devices = (*auth.Store)(nil)

// Senders maps a platform to the provider that reaches it. A platform without a sender is not pushed
// to; with no sender at all, push is off.
type Senders map[string]push.Sender

// platformOf names the platform a target is pushed on. A device paired before the platform was
// recorded is an iPhone: the app shipped on iOS first.
func platformOf(t auth.PushTarget) string {
	if t.Platform == "" {
		return IOS
	}
	return t.Platform
}

// send delivers m to every paired device whose platform has a sender, one provider call per
// platform, in a fixed order. It returns the failures joined, or nil when every provider delivered;
// a platform with no device is not asked.
func (s Senders) send(ctx context.Context, devices Devices, m push.Message) error {
	byPlatform := map[string][]string{}
	for _, t := range devices.PushTargets() {
		p := platformOf(t)
		if s[p] != nil {
			byPlatform[p] = append(byPlatform[p], t.Token)
		}
	}
	platforms := make([]string, 0, len(byPlatform))
	for p := range byPlatform {
		platforms = append(platforms, p)
	}
	sort.Strings(platforms)
	var errs []error
	for _, p := range platforms {
		if err := s[p].Send(ctx, m, byPlatform[p]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// empty reports whether no provider is configured.
func (s Senders) empty() bool {
	for _, sender := range s {
		if sender != nil {
			return false
		}
	}
	return true
}

// Notifier is the notify and remind tools' sender in daemon mode: it pushes the message to every
// paired device a provider reaches. Without a provider it logs that it would have, and succeeds.
type Notifier struct {
	devices Devices
	senders Senders
	log     *slog.Logger
}

var _ tools.Notifier = (*Notifier)(nil)

// NewNotifier builds the notifier.
func NewNotifier(devices Devices, senders Senders, log *slog.Logger) *Notifier {
	return &Notifier{devices: devices, senders: senders, log: log}
}

// Notify pushes n to every reachable paired device.
func (p *Notifier) Notify(ctx context.Context, n tools.Notification) error {
	if p.senders.empty() {
		// Metadata only: no provider is the default in development, so logging the body here would
		// route every reminder's personal text to the log on the common path.
		p.log.Info("notify (no push configured)", "kind", n.Kind, "ws", n.Ws, "len", len(n.Message))
		return nil
	}
	title := n.Title
	if title == "" {
		title = "Nocturn"
	}
	kind := n.Kind
	if kind == "" {
		kind = tools.NotifyKind // the app switches on this; never hand it an empty discriminator
	}
	// kind + ws + itemId + chatId let the app label the notification and open the work item or the
	// conversation it came from on a tap. Each id is omitted when there is nothing to open.
	data := map[string]string{"type": kind, "ws": n.Ws}
	if n.ItemID != "" {
		data["itemId"] = n.ItemID
	}
	if n.ChatID != "" {
		data["chatId"] = n.ChatID
	}
	return p.senders.send(ctx, p.devices, push.Message{Title: title, Body: n.Message, Data: data})
}

// Waker wakes every reachable paired device so it can foreground and answer a pending approval over
// the WebSocket. The push says only that something waits; the decision never travels in it.
type Waker struct {
	devices Devices
	senders Senders
}

var _ hitl.Pusher = (*Waker)(nil)

// NewWaker returns the approval broker's waker: a push when a provider is configured, else hitl's
// logging placeholder, so a daemon without push still runs and says why nothing woke.
func NewWaker(devices Devices, senders Senders, log *slog.Logger) hitl.Pusher {
	if senders.empty() {
		return hitl.NewLogPusher(log)
	}
	return &Waker{devices: devices, senders: senders}
}

// Push wakes every reachable paired device with intent as the visible line.
func (p *Waker) Push(ctx context.Context, intent string) error {
	return p.senders.send(ctx, p.devices, push.Message{
		Title: "Nocturn",
		Body:  intent,
		Data:  map[string]string{"type": "approval"},
	})
}
