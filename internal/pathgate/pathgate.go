// Package pathgate is what a path means to the gate: whether a granted path pattern covers a target,
// and which wider grant to offer the human when asking about one. Every tool that gates on a path
// (file_write, memory_write) uses it, so a pattern means the same thing on every Kind.
package pathgate

import (
	"path"
)

// Match reports whether a granted path pattern covers a target path: "*" covers anything, an equal
// path covers itself, and otherwise path.Match glob semantics apply, where "*" does not cross "/"
// ("notes/*" covers "notes/todo.md" but not "notes/2026/todo.md"). A malformed pattern covers
// nothing. It is the matcher of the permission tree's path target type.
func Match(pattern, target string) bool {
	if pattern == "*" || pattern == target {
		return true
	}
	ok, err := path.Match(pattern, target)
	return err == nil && ok
}

// Suggest is the one widening beyond the exact path an answer may choose: the whole containing
// directory ("notes/todo.md" -> "notes/*"). A target at the root yields none: a root grant would
// be a grant over everything the tool can reach, which is not a step wider, it is the whole thing.
func Suggest(target string) []string {
	dir := path.Dir(target)
	if dir == "." || dir == "/" || dir == "" {
		return nil
	}
	return []string{dir + "/*"}
}
