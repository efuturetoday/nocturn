package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/kinds"
)

// The tools over an item's revisions: work_history reads them, work_restore puts one back.

// The tools' names.
const (
	ToolHistory = "work_history"
	ToolRestore = "work_restore"
)

// RestoreKind is the gate Kind of work_restore: putting back an older version replaces what the item
// says now, which the owner may have written, so it asks, in a chat and for an accepted agent, and a
// spoken session may not.
const RestoreKind = "work.restore"

// RestoreSpec registers RestoreKind.
var RestoreSpec = kinds.Spec{Kind: RestoreKind, Attended: kinds.Ask, Unattended: kinds.Ask}

// historyDesc is work_history's description, naming what a revision keeps from the content's fields.
func historyDesc() string {
	return `List a work item's revisions, newest first: each version of its content (` + strings.Join(ContentKeys(), ", ") +
		`), with its number, when, by whom, its note and which fields it changed. A revision is written whenever an item's content changes; its status and assignee are no part of one. With rev, returns that revision's content in full.`
}

// restoreDesc is work_restore's description.
func restoreDesc() string {
	return `Put an earlier revision of a work item back (work_history lists them): its content (` + strings.Join(ContentKeys(), ", ") +
		`) becomes the newest revision, noted "restored rev N"; nothing is deleted, so the version it replaces can be restored again. The owner is asked first. Returns the item.`
}

func historySchema() *agentkit.Schema {
	return agentkit.Object(
		agentkit.Prop("id", agentkit.String("The item's id")),
		agentkit.Prop("rev", agentkit.Integer("A revision's number, to see its content in full")),
	).Require("id")
}

func restoreSchema() *agentkit.Schema {
	return agentkit.Object(
		agentkit.Prop("id", agentkit.String("The item's id")),
		agentkit.Prop("rev", agentkit.Integer("The number of the revision to put back")),
	).Require("id", "rev")
}

type revisionArgs struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

// seen is the item of a revision tool's call, when the caller sees it.
func (t tooling) seen(ctx context.Context, args string) (revisionArgs, string, error) {
	var a revisionArgs
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return a, "", fmt.Errorf("invalid arguments: %w", err)
	}
	h, err := holder(ctx)
	if err != nil {
		return a, "", err
	}
	if it, ok := t.s.Get(a.ID); !ok || !sees(h, it) {
		return a, "", fmt.Errorf("no work item %q", a.ID)
	}
	return a, h, nil
}

// revisionLine is a revision in work_history's list.
type revisionLine struct {
	Rev     int      `json:"rev"`
	At      string   `json:"at"`
	By      string   `json:"by,omitempty"`
	Note    string   `json:"note,omitempty"`
	Changed []string `json:"changed,omitempty"`
}

// revisionContent is a revision's content as the model is shown it: the collection by its name.
type revisionContent struct {
	Rev         int             `json:"rev"`
	At          string          `json:"at"`
	By          string          `json:"by,omitempty"`
	Note        string          `json:"note,omitempty"`
	Title       string          `json:"title"`
	Type        string          `json:"type"`
	Body        string          `json:"body,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	Collection  string          `json:"collection,omitempty"`
	Place       string          `json:"place,omitempty"`
	RemindAt    string          `json:"remindAt,omitempty"`
	Attachments int             `json:"attachments,omitempty"`
}

func (t tooling) history(ctx context.Context, args string) (string, error) {
	a, _, err := t.seen(ctx, args)
	if err != nil {
		return "", err
	}
	revs, err := t.s.Revisions(a.ID)
	if err != nil {
		return "", err
	}
	if a.Rev != 0 {
		i := slices.IndexFunc(revs, func(r Revision) bool { return r.Rev == a.Rev })
		if i < 0 {
			return "", fmt.Errorf("%w: rev %d of %q (it keeps %d to %d)", ErrNoRevision, a.Rev, a.ID, revs[0].Rev, revs[len(revs)-1].Rev)
		}
		r := revs[i]
		c := r.Content
		out := revisionContent{
			Rev: r.Rev, At: r.At.Format(time.RFC3339), By: r.By, Note: r.Note, Title: c.Title, Type: c.Type,
			Body: c.Body, Data: c.Data, Place: c.Place, Attachments: len(c.Attachments),
		}
		if col, ok := t.s.Collection(c.Collection); ok {
			out.Collection = col.Name
		}
		if !c.RemindAt.IsZero() {
			out.RemindAt = c.RemindAt.Format(time.RFC3339)
		}
		return jsonResult(out)
	}
	out := make([]revisionLine, 0, len(revs))
	for _, r := range slices.Backward(revs) {
		out = append(out, revisionLine{Rev: r.Rev, At: r.At.Format(time.RFC3339), By: r.By, Note: r.Note, Changed: r.Changed})
	}
	return jsonResult(out)
}

func (t tooling) restore(ctx context.Context, args string) (string, error) {
	a, h, err := t.seen(ctx, args)
	if err != nil {
		return "", err
	}
	if a.Rev <= 0 {
		return "", errors.New("missing required field: rev (work_history lists them)")
	}
	it, err := t.s.Restore(a.ID, a.Rev, h)
	if err != nil {
		return "", err
	}
	return jsonResult(t.summaryOf(it))
}
