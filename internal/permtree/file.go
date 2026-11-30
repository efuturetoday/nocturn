package permtree

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// Version is the format of permissions.json this package writes and the only one it reads.
const Version = 1

// file is permissions.json: the version, then the stored rules. Defaults are not in it.
type file struct {
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

// Encode writes the stored rules as permissions.json, sorted by node, target and holder, after
// validating them (see Validate). Writing the bytes to disk, atomically, is the caller's.
func Encode(rules []Rule) ([]byte, error) {
	if err := Validate(rules); err != nil {
		return nil, err
	}
	rs := slices.Clone(rules)
	if rs == nil {
		rs = []Rule{}
	}
	sortRules(rs)
	out, err := json.MarshalIndent(file{Version: Version, Rules: rs}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Decode reads permissions.json. It refuses another version (a missing one included), unknown
// fields, trailing data, an unknown cell or holder, and every rule Validate refuses: a file that says
// something this package cannot read is not half-applied.
func Decode(data []byte) ([]Rule, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f file
	if err := dec.Decode(&f); err != nil {
		return nil, errorf("permissions.json: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errorf("permissions.json: data after the document")
	}
	if f.Version != Version {
		return nil, errorf("permissions.json: version %d, this build reads %d", f.Version, Version)
	}
	if err := Validate(f.Rules); err != nil {
		return nil, err
	}
	if f.Rules == nil {
		f.Rules = []Rule{}
	}
	return f.Rules, nil
}
