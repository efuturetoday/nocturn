// Package voice drives a duplex speech session against an agentkit.LiveLLM, brokering the tool
// calls it issues through the same ToolSet and the same gate machinery a typed chat uses.
//
// It exists because agentkit.Session cannot: Session is a turn loop, and a live conversation has no
// turns. What Session provides on the way — transcript persistence, an event stream, a spend budget
// — this driver re-provides in the shapes a stream needs (a transcript flushed at each spoken
// reply, a wall-clock budget instead of a token budget).
//
// The security posture is unchanged, and deliberately so: the tools come from a ToolSet the caller
// caged, the gate machinery is installed on the ctx every Call runs under, and each tool still
// performs its own gate.Check with its own Kind and Target. Speech is a new way to REACH the tools,
// never a way around them.
package voice
