package devicepush_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"

	"github.com/efuturetoday/nocturn/internal/auth"
	"github.com/efuturetoday/nocturn/internal/devicepush"
	"github.com/efuturetoday/nocturn/internal/hitl"
	"github.com/efuturetoday/nocturn/internal/push"
	"github.com/efuturetoday/nocturn/internal/tools"
	"github.com/efuturetoday/nocturn/internal/work"
)

type devices []auth.PushTarget

func (d devices) PushTargets() []auth.PushTarget { return d }

type recorder struct {
	msgs   []push.Message
	tokens [][]string
}

func (r *recorder) Send(_ context.Context, m push.Message, tokens []string) error {
	r.msgs = append(r.msgs, m)
	r.tokens = append(r.tokens, tokens)
	return nil
}

var paired = devices{
	{Token: "ios-1", Platform: "ios"},
	{Token: "android-1", Platform: "android"},
	{Token: "legacy-1", Platform: ""}, // paired before the platform was recorded
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestNotifier_PushesToAppleDevicesWithItsLabels(t *testing.T) {
	rec := &recorder{}
	n := devicepush.NewNotifier(paired, devicepush.Senders{devicepush.IOS: rec}, discard())
	if err := n.Notify(context.Background(), tools.Notification{Ws: "main", ChatID: "c1", Message: "hello"}); err != nil {
		t.Fatal(err)
	}
	if len(rec.msgs) != 1 {
		t.Fatalf("sent %d pushes, want 1", len(rec.msgs))
	}
	if got, want := rec.tokens[0], []string{"ios-1", "legacy-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tokens = %v, want %v", got, want)
	}
	m := rec.msgs[0]
	if m.Title != "Nocturn" || m.Body != "hello" {
		t.Errorf("message = %+v", m)
	}
	if want := map[string]string{"type": tools.NotifyKind, "ws": "main", "chatId": "c1"}; !reflect.DeepEqual(m.Data, want) {
		t.Errorf("data = %v, want %v", m.Data, want)
	}
}

func TestNotifier_KeepsAKindAndOmitsAnEmptyChat(t *testing.T) {
	rec := &recorder{}
	n := devicepush.NewNotifier(paired, devicepush.Senders{devicepush.IOS: rec}, discard())
	if err := n.Notify(context.Background(), tools.Notification{Ws: "main", Kind: work.RemindKind, ItemID: "w-1", Title: "T"}); err != nil {
		t.Fatal(err)
	}
	m := rec.msgs[0]
	if m.Title != "T" || m.Data["type"] != work.RemindKind || m.Data["itemId"] != "w-1" {
		t.Errorf("message = %+v", m)
	}
	if _, ok := m.Data["chatId"]; ok {
		t.Error("an empty chat id was sent")
	}
}

func TestNotifier_NoSenderNoDevices(t *testing.T) {
	if err := devicepush.NewNotifier(paired, nil, discard()).Notify(context.Background(), tools.Notification{Message: "x"}); err != nil {
		t.Fatalf("without a sender Notify = %v, want nil", err)
	}
	rec := &recorder{}
	if err := devicepush.NewNotifier(devices{{Token: "a", Platform: "android"}}, devicepush.Senders{devicepush.IOS: rec}, discard()).Notify(context.Background(), tools.Notification{Message: "x"}); err != nil || len(rec.msgs) != 0 {
		t.Fatalf("with no Apple device: err = %v, sent = %d", err, len(rec.msgs))
	}
}

func TestWaker(t *testing.T) {
	if _, ok := devicepush.NewWaker(paired, nil, discard()).(*hitl.LogPusher); !ok {
		t.Error("without a sender the waker is not the logging placeholder")
	}
	rec := &recorder{}
	w := devicepush.NewWaker(paired, devicepush.Senders{devicepush.IOS: rec}, discard())
	if err := w.Push(context.Background(), "approve http_read?"); err != nil {
		t.Fatal(err)
	}
	if len(rec.msgs) != 1 || rec.msgs[0].Body != "approve http_read?" || rec.msgs[0].Data["type"] != "approval" {
		t.Fatalf("push = %+v", rec.msgs)
	}
	if got, want := rec.tokens[0], []string{"ios-1", "legacy-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tokens = %v, want %v", got, want)
	}
}

// Each platform goes to its own provider: iOS (and devices paired before the platform was recorded)
// to APNs, Android to FCM, one call per provider. A platform with no provider is skipped.
func TestSenders_RouteByPlatform(t *testing.T) {
	apns, fcm := &recorder{}, &recorder{}
	devs := devices{
		{Token: "ios-1", Platform: "ios"},
		{Token: "android-1", Platform: "android"},
		{Token: "android-2", Platform: "android"},
		{Token: "legacy-1", Platform: ""},
		{Token: "web-1", Platform: "web"},
	}
	n := devicepush.NewNotifier(devs, devicepush.Senders{devicepush.IOS: apns, devicepush.Android: fcm}, discard())
	if err := n.Notify(context.Background(), tools.Notification{Ws: "main", Message: "hi"}); err != nil {
		t.Fatal(err)
	}
	if len(apns.tokens) != 1 || !reflect.DeepEqual(apns.tokens[0], []string{"ios-1", "legacy-1"}) {
		t.Errorf("APNs got %v", apns.tokens)
	}
	if len(fcm.tokens) != 1 || !reflect.DeepEqual(fcm.tokens[0], []string{"android-1", "android-2"}) {
		t.Errorf("FCM got %v", fcm.tokens)
	}

	// Only FCM configured: the approval wake still reaches Android, and iOS is skipped, not failed.
	fcmOnly := &recorder{}
	w := devicepush.NewWaker(devs, devicepush.Senders{devicepush.Android: fcmOnly}, discard())
	if err := w.Push(context.Background(), "approve?"); err != nil {
		t.Fatal(err)
	}
	if len(fcmOnly.msgs) != 1 || fcmOnly.msgs[0].Data["type"] != "approval" {
		t.Errorf("FCM-only wake = %+v", fcmOnly.msgs)
	}
}

// A failing provider is reported; the other platform is still pushed to.
func TestSenders_OneProviderFailing(t *testing.T) {
	ok := &recorder{}
	n := devicepush.NewNotifier(paired, devicepush.Senders{devicepush.IOS: failing{}, devicepush.Android: ok}, discard())
	err := n.Notify(context.Background(), tools.Notification{Message: "x"})
	if err == nil {
		t.Fatal("a failing provider was not reported")
	}
	if len(ok.msgs) != 1 {
		t.Fatalf("the working provider sent %d, want 1", len(ok.msgs))
	}
}

type failing struct{}

func (failing) Send(context.Context, push.Message, []string) error {
	return errors.New("provider down")
}
