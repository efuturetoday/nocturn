package plugin

import (
	"errors"
	"fmt"

	"github.com/efuturetoday/nocturn/internal/profile"
)

// profilePoint is "profile": the fields of the household profile the plugin's code reads. It is handed
// those the owner granted (the nodes profile/<field> in its column), and nothing else of the
// household.
type profilePoint struct{}

var _ Point = (*profilePoint)(nil)

func (profilePoint) Name() string { return "profile" }

func (profilePoint) Validate(m Manifest) error {
	var errs []error
	seen := map[string]bool{}
	for _, f := range m.Profile {
		switch {
		case !profile.Known(f):
			errs = append(errs, fmt.Errorf("field %q (want one of %v)", f, profile.Fields))
		case seen[f]:
			errs = append(errs, fmt.Errorf("field %q given twice", f))
		}
		seen[f] = true
	}
	return errors.Join(errs...)
}

// ProfileFields is the profile fields the plugin declares it reads.
func (m Manifest) ProfileFields() []profile.Field {
	out := make([]profile.Field, 0, len(m.Profile))
	for _, f := range m.Profile {
		out = append(out, profile.Field(f))
	}
	return out
}
