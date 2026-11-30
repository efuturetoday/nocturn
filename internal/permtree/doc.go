// Package permtree is the permission tree: one tree per workspace that says, for every holder, which
// tools and secrets exist and what each may do. It is the pure core of the model in
// permissions-redesign.md (sections 3 and 5); internal/workspace wires it (policy.go, permissions.go):
// every gate check is its Decide, every cage its Offered, every remembered answer a rule RuleFor made.
// The holder rides the ctx (WithHolder), set by the surface that started the work.
//
// # The model
//
// A Node is a tool from a source (builtin, plugin, mcp), a secret, or a field of the household profile
// (profile/<field>), named by a path whose prefixes are groups ("mcp/portainer/deploy_stack" under
// "mcp/portainer" under "mcp"). A tool may have a TargetType (Host, Path, Address, Glob, SSH); its
// target patterns are then children of it. Each type owns its matcher (netgate, pathgate,
// mail.AddressMatch, a plain glob, sshgate) and the widenings it offers.
//
// A Holder is a column, set by the surface that started the work: Chat, InChat(id) (a chat's own
// timed Allows), Agent(name), Remote(device), Voice, Extension(name) (an extension's own code),
// Widget(name) and Watch(name) (a standing tool call the scheduler makes). A Cell is Unset, Off, Ask
// or Allow. A Rule is one cell at one place for one holder, with an expiry, a
// lock and its Source.
//
// Stored rules (permissions.json, Encode and Decode) lie over a Defaults layer computed from code
// (Table, FromSpec from a kinds.Spec), which is never stored and shows as OriginDefault.
//
// # Deciding
//
// Decide is the cell of one call. Every target must pass: the answer is the most restrictive over
// them. A place resolves by walking up from it, first the stored layer, then the default layer:
//
//   - a stored rule at the place itself decides;
//   - Off and Ask are inherited from above, Allow is not: an Allow above counts as Ask, so a tool a
//     server adds starts at Ask, never at the server's Allow;
//   - a stored Off above beats the default layer, and a stored Ask above beats it unless the default
//     is Off; a stored Allow above leaves the default to decide;
//   - nothing anywhere is Off.
//
// InChat(id) sees Chat's rules too: at one place an Off from either wins, otherwise the chat's own.
// Expired rules count for nothing. Offered lists what is not Off, which is all the model is shown.
//
// # Answers
//
// RuleFor turns an answer to an ask into the rule to store: Once none, ForAWhile a timed Allow in the
// asking chat's column, Always an Allow in Chat's, on the target or a widening its type offers. Only
// a chat's ask is remembered; Allow for an agent, a remote device or voice is the owner's edit. A
// locked place refuses an answer's Allow.
//
// View is the tree as a UI renders it, with each cell's Effect: set, timed, inherited, default, none.
//
// # Open points
//
// Where the concept is silent or could be read two ways, the stricter reading is built:
//
//  1. Allow on a tool with a target type covers no target: its targets are its children, and Allow is
//     not inherited. Allowing every target is the pattern "*" written out, in a stored rule or a
//     default (FromSpec takes the target for that reason). A call to such a tool without targets gets
//     the node's cell with Allow counted as Ask; targets given to a tool without a mapping are Off.
//  2. An Allow above is not skipped on the way up but counts as Ask, for every holder: nearest wins.
//  3. A stored Off or Ask above a default beats it (the owner over code), except that a default Off
//     still beats an inherited Ask.
//  4. Several patterns matching one target: the most restrictive wins, not the most specific.
//  5. A lock is the place's, not a holder's: a lock on any holder's rule, or on a default, holds for
//     the node, everything below it and, on a pattern, the targets it covers. It also silences Allows
//     earlier answers set there; the owner's Allows stand.
//  6. An answer cannot lift Off (RuleFor refuses ErrOff), and a target that is itself a pattern ("*")
//     cannot be answered.
//  7. InChat rules must be timed Allows, and nothing else may be timed.
//  8. A secret has no target patterns: its destinations are exact hosts (case folded), a call sending
//     it anywhere else or nowhere is Off, and a secret without a destination is not offered. Who uses
//     it is its cells; an extension's own code is the holder Extension(name), set by installing it.
//  9. A widget and a watch have no default anywhere, which is Off, and like an extension's own code
//     no answer sets anything in their columns: what they may call is what accepting their request
//     wrote. FromSpec gives an agent and a remote device Off: an agent has nothing until the owner
//     accepts its tools: request, a remote device nothing the owner did not expose. Accepting writes
//     owner rules (typically the Kind's unattended rule per requested tool).
//  10. Offered takes the time, since timed rules decide.
//  11. Rules on nodes the tree no longer has decide nothing but are kept (Unplaced); they would apply
//     again if the node returned, so whoever removes an extension should drop them.
//  12. The address matcher is internal/mail's, which brings the mail client's imports with it; a
//     leaf package for it, as netgate and pathgate are, would keep this core small.
package permtree
