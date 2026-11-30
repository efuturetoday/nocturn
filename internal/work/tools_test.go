package work_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/secret"
	"github.com/efuturetoday/nocturn/internal/turnctx"
	"github.com/efuturetoday/nocturn/internal/work"
)

func tools(t *testing.T, s *work.Store, env work.Env) map[string]agentkit.Tool {
	t.Helper()
	ts, err := s.Tools(env)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]agentkit.Tool{}
	for _, tl := range ts {
		out[tl.Spec().Name] = tl
	}
	return out
}

func as(h permtree.Holder) context.Context {
	return permtree.WithHolder(turnctx.WithChatID(context.Background(), "c1"), h)
}

// env is a workspace with one chat, c1, that holds the ref "photo", and an agent named mail.
func env() work.Env {
	return work.Env{
		Link: func(ctx context.Context) *work.Link { return &work.Link{ID: turnctx.ChatID(ctx), Upto: 4} },
		Attach: func(_ context.Context, refs []string) ([]work.Attachment, error) {
			var out []work.Attachment
			for _, r := range refs {
				if r != "photo" {
					return nil, errors.New("attachment " + r + " is not in this conversation")
				}
				out = append(out, work.Attachment{Ref: r, MIME: "image/jpeg"})
			}
			return out, nil
		},
		Agent: func(name string) bool { return name == "mail" },
	}
}

func call(t *testing.T, tl agentkit.Tool, ctx context.Context, args string) (map[string]any, error) {
	t.Helper()
	out, err := tl.Call(ctx, args)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("result %q: %v", out, err)
	}
	return m, nil
}

func TestCreate_CarriesLinkAndAttachmentsHostSide(t *testing.T) {
	s := work.New(work.Builtins())
	ts := tools(t, s, env())
	res, err := call(t, ts[work.ToolCreate], as(permtree.InChat("c1")),
		`{"title":"Dentist on 4 Dec","body":"Dr. Weber, Hauptstr. 3","remind_at":"in 2h","place":"Hauptstr. 3","attachments":["photo"]}`)
	if err != nil {
		t.Fatal(err)
	}
	it, _ := s.Get(res["id"].(string))
	if it.Link == nil || it.Link.ID != "c1" || it.Link.Upto != 4 {
		t.Fatalf("link = %+v", it.Link)
	}
	if len(it.Attachments) != 1 || it.Attachments[0].Ref != "photo" || it.Place != "Hauptstr. 3" || it.When().IsZero() {
		t.Fatalf("item = %+v", it)
	}
	if it.By != "chat:c1" || it.Assignee != work.Owner || it.Status != work.StatusOpen {
		t.Fatalf("who = %q %q %q", it.By, it.Assignee, it.Status)
	}
}

func TestCreate_AnUnknownRefIsAnErrorTheModelCanFix(t *testing.T) {
	s := work.New(work.Builtins())
	_, err := tools(t, s, env())[work.ToolCreate].Call(as(permtree.InChat("c1")), `{"title":"x","attachments":["made-up"]}`)
	if err == nil || !strings.Contains(err.Error(), "made-up") {
		t.Fatalf("err = %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatal("an item was kept with a ref that does not exist")
	}
}

func TestCreate_AQuestionForTheOwnerWaitsOnThem(t *testing.T) {
	s := work.New(work.Builtins())
	res, err := call(t, tools(t, s, env())[work.ToolCreate], as(permtree.Agent("mail")), `{"title":"Which address for the invoice?","type":"question"}`)
	if err != nil {
		t.Fatal(err)
	}
	if res["status"] != "waiting" || res["assignee"] != "owner" {
		t.Fatalf("question = %v", res)
	}
}

func TestCreate_Refusals(t *testing.T) {
	s := work.New(work.Builtins())
	store := secret.NewStore()
	store.Set("api", []byte("SUPERSECRETVALUE123"))
	e := env()
	e.Scanner = secret.NewScanner(store)
	create := tools(t, s, e)[work.ToolCreate]
	for _, args := range []string{
		`{"body":"no title"}`,
		`{"title":"x","type":"draft"}`,
		`{"title":"x","assignee":"agent:nobody"}`,
		`{"title":"x","remind_at":"whenever"}`,
		`{"title":"leak SUPERSECRETVALUE123"}`,
	} {
		if _, err := create.Call(as(permtree.InChat("c1")), args); err == nil {
			t.Errorf("%s was accepted", args)
		}
	}
	if _, err := create.Call(context.Background(), `{"title":"x"}`); err == nil {
		t.Error("a call without a holder was accepted")
	}
}

func TestAnAgentSeesOnlyItsOwnAndNeverEditsADraft(t *testing.T) {
	s := work.New(work.Builtins())
	mine, _ := s.Create(work.Item{Title: "for mail", Type: work.TypeTask, Status: work.StatusOpen, Assignee: "agent:mail"})
	theirs, _ := s.Create(task("for the owner"))
	d, _ := s.Create(draft())
	ts := tools(t, s, env())

	out, err := ts[work.ToolList].Call(as(permtree.Agent("mail")), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, mine.ID) || strings.Contains(out, theirs.ID) {
		t.Fatalf("agent's list = %s", out)
	}
	if _, err := ts[work.ToolUpdate].Call(as(permtree.Agent("mail")), `{"id":"`+theirs.ID+`","status":"done"}`); err == nil {
		t.Fatal("an agent changed an item it does not see")
	}
	if _, err := ts[work.ToolUpdate].Call(as(permtree.InChat("c1")), `{"id":"`+d.ID+`","status":"done"}`); err == nil {
		t.Fatal("a draft was changed through the tool")
	}
	res, err := call(t, ts[work.ToolUpdate], as(permtree.Agent("mail")), `{"id":"`+mine.ID+`","status":"done","note":"sent"}`)
	if err != nil || res["status"] != "done" {
		t.Fatalf("update = %v, %v", res, err)
	}
	got, _ := s.Get(mine.ID)
	if !slices.ContainsFunc(got.History, func(c work.Change) bool { return c.Note == "sent" }) {
		t.Fatalf("history = %+v", got.History)
	}
}

func TestRemindAliasesMakeItemsWithATime(t *testing.T) {
	s := work.New(work.Builtins())
	ts := tools(t, s, env())
	res, err := call(t, ts[work.ToolRemind], as(permtree.InChat("c1")), `{"when":"in 1h","message":"stretch"}`)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := s.Get(res["id"].(string))
	if !ok || it.Title != "stretch" || it.When().IsZero() || res["fireAt"] == "" {
		t.Fatalf("remind made %+v (%v)", it, res)
	}
	out, err := ts[work.ToolRemindList].Call(as(permtree.InChat("c1")), `{}`)
	if err != nil || !strings.Contains(out, "stretch") {
		t.Fatalf("remind_list = %s, %v", out, err)
	}
}

func TestParseWhen(t *testing.T) {
	now := time.Date(2026, 11, 29, 8, 0, 0, 0, time.Local)
	cases := map[string]time.Time{
		"in 30m":                    now.Add(30 * time.Minute),
		"2026-12-01T09:00":          time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local),
		"2026-12-01 09:30":          time.Date(2026, 12, 1, 9, 30, 0, 0, time.Local),
		"2026-12-01":                time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local),
		"2026-12-01T09:00:00+01:00": time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, err := work.ParseWhen(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("ParseWhen(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"in -5m", "in 0s", "tomorrow"} {
		if _, err := work.ParseWhen(bad, now); err == nil {
			t.Errorf("ParseWhen(%q) accepted", bad)
		}
	}
}

func TestParkedResultTurnsAParkIntoANote(t *testing.T) {
	f := work.ParkedResult(nil)
	out, err := f(context.Background(), "mail_send", "", errors.Join(errors.New("gate: approver"), &work.Parked{ID: "w-1"}))
	if err != nil || !strings.Contains(out, "w-1") {
		t.Fatalf("parked = %q, %v", out, err)
	}
	other := errors.New("boom")
	if _, err := f(context.Background(), "x", "", other); !errors.Is(err, other) {
		t.Fatalf("other error = %v", err)
	}
}

// work_create tells the model every type a tool may make, from the registry: its name, what it is for,
// the fields of its data, and which is the default. A parked type is not among them.
func TestCreateDescribesEveryRegisteredType(t *testing.T) {
	s := work.New(work.Builtins())
	create := tools(t, s, env())[work.ToolCreate]
	desc := create.Spec().Description
	for _, ty := range work.Builtins().List() {
		line := "\n- " + ty.Name + ": " + ty.Description
		if ty.Parked {
			if strings.Contains(desc, line) {
				t.Errorf("the parked type %s is offered", ty.Name)
			}
			continue
		}
		if !strings.Contains(desc, line) {
			t.Errorf("type %s is not described: %s", ty.Name, desc)
		}
	}
	if !strings.Contains(desc, "- "+work.DefaultType+": ") || !strings.Contains(desc, "(the default)") {
		t.Errorf("the default type is not named: %s", desc)
	}
	if !strings.Contains(desc, "ingredients!: [{done, text!}]") {
		t.Errorf("a type's fields are not shown: %s", desc)
	}
}
