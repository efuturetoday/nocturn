package widget

import (
	"errors"
	"time"
)

// push runs when the source says something changed: an MCP server's resource subscription
// (resources/subscribe, notifications/resources/updated). The engine subscribes through its Pusher
// when it has one and the server supports it; Every is the fallback that holds when it does not, and
// the floor a push cannot go beneath.
type pushConfig struct {
	// Resource is the resource's URI on the source's server.
	Resource string `json:"resource"`
	// Every is how often to run when no push arrives (default an hour).
	Every string `json:"every,omitempty"`
}

type push struct {
	resource string
	every    time.Duration
}

var _ Pushed = push{}

func newPush(c pushConfig) (Refresh, error) {
	if c.Resource == "" || len(c.Resource) > 512 {
		return nil, errors.New("push needs the resource URI it is told about, at most 512 bytes")
	}
	every := time.Hour
	if c.Every != "" {
		d, err := parseEvery(c.Every)
		if err != nil {
			return nil, err
		}
		every = d
	}
	return push{resource: c.Resource, every: every}, nil
}

func (p push) Resource() string { return p.resource }

func (p push) Every() time.Duration { return p.every }

func (p push) Next(_ Clock, last, now time.Time) time.Time {
	if last.IsZero() {
		return now
	}
	return last.Add(p.every)
}
