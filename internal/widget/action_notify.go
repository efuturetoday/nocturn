package widget

import (
	"context"
	"errors"
)

// notify tells the household, out of band: "E5 at 1.62 € at Aral".
type notifyConfig struct {
	Title   text `json:"title,omitempty"`
	Message text `json:"message"`
}

type notifyAction struct{ c notifyConfig }

func newNotify(c notifyConfig) (Action, error) { return notifyAction{c}, nil }

func (n notifyAction) Validate(m Mapping) error {
	return errors.Join(n.c.Title.check(m, "notify title", false), n.c.Message.check(m, "notify message", true))
}

func (n notifyAction) Run(ctx context.Context, env ActionEnv, o Observation) error {
	if env.Notify == nil {
		return errors.New("nobody to notify")
	}
	title := n.c.Title.fill(o.Values)
	if title == "" {
		title = env.Title
	}
	return env.Notify(ctx, title, n.c.Message.fill(o.Values))
}
