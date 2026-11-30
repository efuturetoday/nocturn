// Package mcpserver speaks the server side of the Model Context Protocol over Streamable HTTP, for
// tools: initialize, ping, tools/list and tools/call, answered as JSON. It is protocol only — who may
// call and which tools exist is the caller's (internal/serve authenticates, a workspace is the
// Backend) — so the wire format is decided in one place and tested against nocturn's own MCP client.
//
// The server is stateless: it assigns no Mcp-Session-Id and opens no server-to-client stream, so GET
// and DELETE answer 405, which the spec allows. Every request carries everything it needs.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/efuturetoday/nocturn/agentkit"
)

// LatestProtocolVersion is the newest MCP revision this server speaks; it answers an initialize
// asking for a revision it does not know with this one, and the client decides whether to go on.
const LatestProtocolVersion = "2025-11-25"

// supportedProtocolVersions are the revisions whose tools-over-HTTP subset this server implements;
// they do not differ in it.
var supportedProtocolVersions = map[string]bool{
	"2025-11-25": true,
	"2025-06-18": true,
	"2025-03-26": true,
}

// maxRequestBytes caps one request body. A tool's arguments can carry a file's content.
const maxRequestBytes = 4 << 20

// JSON-RPC error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

// Backend is what an endpoint serves: the tools it offers and a way to call one. Call's error is a
// tool's failure (a gate denial included), reported to the client as a tool result with isError, so
// the model on the far side sees it and can adjust; a name not in Tools never reaches Call.
type Backend interface {
	Tools() []agentkit.ToolSpec
	Call(ctx context.Context, name, args string) (string, error)
}

// Info describes the server in its initialize result.
type Info struct {
	Name, Version string
	// Instructions is shown to the client's model: what this server is and how its tools behave.
	Instructions string
}

// request is one JSON-RPC message from the client. A message without an id is a notification, and
// one with a result or an error is a response to a server request (this server sends none).
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve answers one HTTP request to an MCP endpoint backed by b. The caller has already decided that
// the request may reach b.
func Serve(w http.ResponseWriter, r *http.Request, b Backend, info Info) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "this MCP endpoint is stateless: POST only", http.StatusMethodNotAllowed)
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	// After initialize a client names the revision it negotiated; one this server never offered is a
	// client talking to something else.
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !supportedProtocolVersions[v] {
		http.Error(w, "unsupported MCP-Protocol-Version "+v, http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBytes+1))
	if err != nil {
		http.Error(w, "could not read the request", http.StatusBadRequest)
		return
	}
	if len(body) > maxRequestBytes {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 && trimmed[0] == '[' {
		writeError(w, nil, codeInvalidRequest, "batched messages are not supported")
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, nil, codeParse, "not a JSON-RPC message: "+err.Error())
		return
	}
	if len(req.ID) == 0 || req.Result != nil || req.Error != nil {
		// A notification (notifications/initialized, cancelled …) or a response: accepted, no body.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeError(w, req.ID, codeInvalidRequest, "not a JSON-RPC 2.0 request")
		return
	}

	switch req.Method {
	case "initialize":
		writeResult(w, req.ID, initialize(req.Params, info))
	case "ping":
		writeResult(w, req.ID, map[string]any{})
	case "tools/list":
		writeResult(w, req.ID, map[string]any{"tools": toolList(b.Tools())})
	case "tools/call":
		callTool(w, r.Context(), req, b)
	default:
		writeError(w, req.ID, codeMethodNotFound, "method not found: "+req.Method)
	}
}

// initialize answers with the client's revision when this server speaks it, else its latest.
func initialize(params json.RawMessage, info Info) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := LatestProtocolVersion
	if supportedProtocolVersions[p.ProtocolVersion] {
		version = p.ProtocolVersion
	}
	result := map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]string{"name": info.Name, "version": info.Version},
	}
	if info.Instructions != "" {
		result["instructions"] = info.Instructions
	}
	return result
}

// toolList renders the tools for tools/list, their schemas in the JSON Schema spelling (lowercase
// types) MCP uses.
func toolList(specs []agentkit.ToolSpec) []map[string]any {
	out := make([]map[string]any, 0, len(specs))
	for _, s := range specs {
		out = append(out, map[string]any{
			"name":        s.Name,
			"description": s.Description,
			"inputSchema": s.Parameters.Render(func(t agentkit.SchemaType) string { return string(t) }),
		})
	}
	return out
}

// callTool runs tools/call. A name the backend does not offer is a protocol error; anything that
// goes wrong in the tool is a result with isError.
func callTool(w http.ResponseWriter, ctx context.Context, req request, b Backend) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
		writeError(w, req.ID, codeInvalidParams, "tools/call needs a name")
		return
	}
	known := false
	for _, s := range b.Tools() {
		if s.Name == p.Name {
			known = true
			break
		}
	}
	if !known {
		writeError(w, req.ID, codeInvalidParams, "unknown tool: "+p.Name)
		return
	}
	args := "{}"
	if len(p.Arguments) > 0 && string(p.Arguments) != "null" {
		args = string(p.Arguments)
	}
	out, err := b.Call(ctx, p.Name, args)
	if err != nil {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return // the client went away; there is nobody to answer
		}
		writeResult(w, req.ID, toolResult(err.Error(), true))
		return
	}
	writeResult(w, req.ID, toolResult(out, false))
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]string{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func writeResult(w http.ResponseWriter, id json.RawMessage, result any) {
	write(w, map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	var rid any = id
	if len(id) == 0 {
		rid = nil
	}
	write(w, map[string]any{"jsonrpc": "2.0", "id": rid, "error": rpcError{Code: code, Message: msg}})
}

func write(w http.ResponseWriter, msg any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(msg)
}
