package envvar_test

import (
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/envvar"
)

func TestBool(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]bool{
		"1": true, "true": true, "TRUE": true, "True": true, "yes": true, "on": true, " true\n": true,
		"": false, "0": false, "false": false, "FALSE": false, "no": false, "off": false,
	} {
		got, err := envvar.Bool("X", value)
		if err != nil || got != want {
			t.Errorf("Bool(%q) = %v, %v; want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"2", "y", "enabled", "truthy"} {
		if _, err := envvar.Bool("NOCTURN_X", value); err == nil || !strings.Contains(err.Error(), "NOCTURN_X") {
			t.Errorf("Bool(%q) = %v, want an error naming the variable", value, err)
		}
	}
}
