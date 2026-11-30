// Package archtest holds the architecture as tests: the layering the docs state
// (.agents/docs/architecture.md, .agents/docs/conventions.md, ADR-11, ADR-13, ADR-22, ADR-26),
// checked over every package of every module in go.work. It has no code of its own.
//
// The import graph comes from `go list -json`, the types from the source checked against the
// compiler's export data, so the checks need nothing outside the standard library. What already
// breaks a rule is listed in the test beside the rule, each entry with its reason; a new violation
// fails, and so does an entry that no longer matches anything.
//
//	go test ./internal/archtest
package archtest
