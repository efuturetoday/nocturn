package workspace

import (
	"context"
	"slices"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/agent"
	"github.com/efuturetoday/nocturn/internal/memory"
	"github.com/efuturetoday/nocturn/internal/permtree"
)

// This file is how a workspace's tools become CAGES. What a holder has is what the permission tree
// offers it (Permissions.cage): the base tools whose node is not Off for it, code_run only when it is
// offered — dispatching over exactly those base tools, never further — and the sub-agent, plugin and
// MCP tools it is offered. The cage is read from the tree when it is needed, so a request the owner
// accepted or a rule they set is there in the next turn.

// subAgentTool is the tool that delegates to a declared agent. Calling it is the caller's decision;
// the agent's work is its own: it runs under the agent's holder, in the agent's cage, read when it is
// called. So an agent asked from a chat has what it was accepted for, and never the chat's grants.
//
// The sub-agent's prompt carries the memory index too, but only the part its cage can maintain —
// AgentTool applies caller options after its own, so this wins over the WithSystem it sets.
func subAgentTool(a agent.Agent, llm agentkit.LLM, mem *memory.Store, cageOf func(permtree.Holder) (agentkit.ToolSet, error)) (agentkit.Tool, error) {
	declared := agentkit.Agent{Name: a.Name, Instructions: a.Instructions, Model: a.Model, Effort: a.Effort}
	spec := agentkit.AgentTool(declared, llm, nil).Spec()
	return agentkit.NewTool(spec.Name, spec.Description, func(ctx context.Context, args string) (string, error) {
		h := permtree.Agent(a.Name)
		cage, err := cageOf(h)
		if err != nil {
			return "", err
		}
		sub := agentkit.AgentTool(declared, llm, cage,
			agentkit.WithSystemFunc(func() string { return composePrompt(a.Instructions, mem, cage) }),
		)
		return sub.Call(permtree.WithHolder(ctx, h), args)
	}, agentkit.WithSchema(spec.Parameters))
}

// requestedTools is what an agent's tools: asks for, among the built-in tools there can be: every
// name its filter matches, code_run included when it names it. An agent's request is for built-in
// tools only, as its cage was before the tree; anything else is the owner's to set in the tree.
func requestedTools(a agent.Agent) []string {
	var out []string
	for name := range builtinTools {
		if name != "skill_load" && a.Matches(name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// toolNames lists a toolset's tools, sorted — a map has no order, and a list that reshuffles itself
// between two looks is unreadable.
func toolNames(ts agentkit.ToolSet) []string {
	out := make([]string, 0, len(ts))
	for _, s := range ts.Specs() {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}
