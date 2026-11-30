package hitl_test

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/gate"
	"github.com/efuturetoday/nocturn/internal/hitl"
)

// An approval carries what the workspace knew of the ask, the summary of the call's arguments and
// the moment it gives up.
func TestAsk_PresentsDetailArgsAndDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := hitl.NewBroker(nil, discard())
		sink := newFakeSink()
		b.Attach(context.Background(), sink)

		tool, err := agentkit.NewTool("http_read", "", func(ctx context.Context, _ string) (string, error) {
			ctx = hitl.WithDetail(ctx, hitl.Detail{Ws: "main", Holder: "agent:backup", Secret: "portainer-api", Locked: true, While: 2 * time.Hour})
			go b.Ask(ctx, gate.Action{Tool: "http_read", Kind: "net", Target: "a.example.com"}, gate.RecallNever, nil)
			return "", nil
		})
		if err != nil {
			t.Fatal(err)
		}
		set, err := agentkit.NewToolSet(tool)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := set.Call(context.Background(), "http_read", `{"url":"https://a.example.com/x","method":"GET"}`); err != nil {
			t.Fatal(err)
		}
		a := <-sink.gotApproval
		want := hitl.Detail{Ws: "main", Holder: "agent:backup", Secret: "portainer-api", Locked: true, While: 2 * time.Hour}
		if a.Detail != want {
			t.Errorf("Detail = %+v, want %+v", a.Detail, want)
		}
		if a.Args != "method=GET url=https://a.example.com/x" {
			t.Errorf("Args = %q", a.Args)
		}
		if !a.At.Equal(start) || a.Expires.Sub(a.At) != 2*time.Minute {
			t.Errorf("asked at %v, expires %v, want the moment of the ask and the broker's two minutes", a.At, a.Expires)
		}
		if w := b.Waiting(); len(w) != 1 || w[0].ID != a.ID {
			t.Errorf("Waiting = %+v, want the one ask", w)
		}
		time.Sleep(3 * time.Minute) // let the ask time out inside the bubble
	})
}

func TestSummarize(t *testing.T) {
	long := strings.Repeat("x", 500)
	tests := []struct {
		name, in, want string
	}{
		{"keys in order, strings bare, other values as JSON", `{"b":2,"a":"x y","c":["p"]}`, `a=x y b=2 c=["p"]`},
		{"lines and control characters become spaces", "{\"note\":\"line1\\nline2\\u0007done\"}", "note=line1 line2 done"},
		{"a value is cut", `{"body":"` + long + `"}`, "body=" + strings.Repeat("x", 79) + "…"},
		{"not JSON is cut as it came", "plain\ntext", "plain text"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		if got := hitl.Summarize(tt.in); got != tt.want {
			t.Errorf("%s: Summarize = %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := hitl.Summarize(`{"a":"` + long + `","b":"` + long + `","c":"` + long + `","d":"` + long + `"}`); len([]rune(got)) > 240 {
		t.Errorf("the whole line is %d runes, want at most 240", len([]rune(got)))
	}
}
