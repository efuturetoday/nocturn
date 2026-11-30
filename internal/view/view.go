// Package view computes what a surface shows of a workspace, once, for the terminal and the app
// alike.
//
// Both surfaces show the same things: a workspace's chats and agents, its extensions and how its
// servers fared, the permissions it has given, its work items, the household's devices. Each used to
// work that out for itself, the terminal from the domain types and the daemon by copying them into
// structs of its own, and two answers to "which servers are down" are two answers that can disagree.
// Here every domain value is mapped once into a plain struct, and both surfaces take that struct:
// tui renders it, serve sends it.
//
// The structs ARE the wire format. They carry the json tags the app reads them by, serve puts them
// into its messages as they are (ADR-26), and the app's TypeScript types are generated from them
// (tygo.yaml, ADR-27). So a field is on the wire because a struct in this package names it, never because a domain struct
// grew one: a field added to chat.Meta or auth.Device for the daemon's own use reaches no device
// until somebody adds it here. shape_test.go pins the bytes.
//
// What the package reads it names in small interfaces of its own (roles.go), which the workspace and
// the device registry play; the workspace does not import this package. Changing anything is not
// here: firing an agent, installing, forgetting a grant need no view, and each surface names the
// actions it calls itself.
package view

// list maps a domain list to its view, keeping nil apart from empty. The two encode differently
// (null against []), the app reads some lists either way, and a mapping that turned one into the
// other would change the protocol while looking like a copy.
func list[T, V any](in []T, to func(T) V) []V {
	if in == nil {
		return nil
	}
	out := make([]V, len(in))
	for i, v := range in {
		out[i] = to(v)
	}
	return out
}

// items maps a domain list to its view and never answers null. For the lists the daemon has always
// sent as [] when there was nothing in them, which the app iterates without a guard.
func items[T, V any](in []T, to func(T) V) []V {
	out := make([]V, 0, len(in))
	for _, v := range in {
		out = append(out, to(v))
	}
	return out
}
