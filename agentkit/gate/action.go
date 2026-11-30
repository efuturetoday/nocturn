package gate

// Action is the thing being gated: the Tool whose call it is, a Kind — the tool's own name, or a
// shared axis such as "net" for a host allowlist — and, when the action reaches one, the runtime
// Target (a host, a path). Target is "" for a Kind with no target.
//
// Tool is filled in by Check from the ctx (agentkit.CallingTool) when the call site leaves it empty,
// so a tool checking its own target never has to name itself, and a policy can tell which tool asks
// even where two tools share one Kind. Outside any tool call it stays "".
type Action struct {
	Tool   string
	Kind   string
	Target string
}
