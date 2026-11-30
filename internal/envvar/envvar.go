// Package envvar reads a setting out of an environment variable the one way every reader shares: a
// boolean is taken as people write one, and a value that is not one is an error naming the
// variable, never a quiet false.
package envvar

import (
	"fmt"
	"strings"
)

// Bool parses the value of the boolean variable name: 1, true, yes or on, and 0, false, no or off,
// in any case and with surrounding space ignored. Empty, the variable unset, is false.
func Bool(name, value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "", "0", "false", "no", "off":
		return false, nil
	}
	return false, fmt.Errorf("%s=%q: not a boolean (1/0, true/false, yes/no, on/off)", name, value)
}
