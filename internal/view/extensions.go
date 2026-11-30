package view

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/efuturetoday/nocturn/internal/skill"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// Skill is one skill on disk.
type Skill struct {
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Bytes       int    `json:"bytes"`
	// PartOf names the extension whose folder also carries code or a server declaration, empty for
	// a skill of its own. Such a skill can be neither switched off nor deleted on its own: it belongs
	// to that extension and goes when it does. It is listed anyway, because it is in front of the
	// model — a page that said "no skills" while the prompt carried one would be lying about the only
	// thing it exists to show.
	PartOf string `json:"partOf,omitempty"`
}

// Skills is every skill, disabled ones included — a list that omitted them could not offer switching
// one back on. A shelf that cannot be read shows as empty.
func Skills(s Shelf) []Skill {
	entries, err := s.Skills()
	if err != nil {
		entries = nil
	}
	return items(entries, func(e skill.Entry) Skill {
		return Skill{
			Name: e.Name, Folder: e.Folder, Description: e.Description,
			Enabled: e.Enabled, Bytes: e.Bytes, PartOf: e.PartOf,
		}
	})
}

// Plugin is one installed plugin: its name and how many tools it contributes.
//
// Names and the tools they contribute, no more. What a plugin may REACH is decided by its manifest
// and asked about at the gate; a list of what is installed is inventory, not authority, so it says
// what is there and lets the catalog entry — which carries the manifest — say what it asks for.
type Plugin struct {
	Name  string `json:"name"`
	Tools int    `json:"tools"`
	// Proposals are target mappings read off the schemas of its tools that map none, for the owner to
	// accept (see TargetProposal).
	Proposals []TargetProposal `json:"proposals,omitempty"`
}

// PluginSettings is one plugin's settings as the app edits them: the form, the stored values, and its
// credentials by name. A credential's value never travels to a device; only whether one is stored.
type PluginSettings struct {
	Plugin      string             `json:"plugin"`
	Schema      json.RawMessage    `json:"schema,omitempty" tstype:"form.Schema"` // the manifest's settings form, absent when none
	Values      map[string]string  `json:"values"`                                // the stored settings values (config.json), never a credential
	Credentials []PluginCredential `json:"credentials"`
	Missing     []string           `json:"missing,omitempty"` // required settings and credentials not supplied yet
}

// PluginCredential is one credential a plugin declares, as the app shows it.
type PluginCredential struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Host  string `json:"host,omitempty"`
	Set   bool   `json:"set"` // a value (or a reference) is stored; the value itself never travels to a device
	// Secret is the alias of the secret it takes its value from, when it points at one.
	Secret string `json:"secret,omitempty"`
}

// PluginSettingsOf is a plugin's settings as the app edits them.
func PluginSettingsOf(s workspace.PluginSettings) PluginSettings {
	values := make(map[string]string, len(s.Values))
	maps.Copy(values, s.Values)
	return PluginSettings{
		Plugin: s.Plugin, Schema: s.Schema, Values: values, Missing: s.Missing,
		Credentials: items(s.Credentials, func(c workspace.PluginCredential) PluginCredential {
			return PluginCredential{Name: c.Name, Label: c.Label, Host: c.Host, Set: c.Set, Secret: c.Secret}
		}),
	}
}

// TargetProposal is a target mapping nocturn read off the input schema of a plugin's or an MCP
// server's tool that has none: the tool, the target type and the arguments (JSON pointers) that would
// carry its targets. It is a proposal and nothing more. Until the owner accepts a mapping the tool is
// decided whole, so allowing it allows it with any arguments.
type TargetProposal struct {
	Tool string   `json:"tool"`
	Type string   `json:"type"`
	Args []string `json:"args"`
}

// Plugins is the plugins the running workspace loaded.
func Plugins(i Installed) []Plugin {
	inv := i.Inventory()
	return items(inv.Plugins, func(name string) Plugin {
		return Plugin{Name: name, Tools: toolsOf(inv.Tools, name), Proposals: proposalsOf(inv.Proposals[name])}
	})
}

// proposalsOf is an extension's proposals as a client shows them; none is nil, so the field is left
// out.
func proposalsOf(ps []workspace.TargetProposal) []TargetProposal {
	if len(ps) == 0 {
		return nil
	}
	return items(ps, func(p workspace.TargetProposal) TargetProposal {
		return TargetProposal{Tool: p.Tool, Type: string(p.Target.Type), Args: slices.Clone(p.Target.Args)}
	})
}

// toolsOf counts the workspace tools a plugin contributed. They are namespaced <plugin>_<tool>, which
// is the only link between the two lists — the inventory is derived per call and holds no back
// reference.
func toolsOf(tools []string, plugin string) int {
	n := 0
	prefix := plugin + "_"
	for _, t := range tools {
		if len(t) > len(prefix) && strings.HasPrefix(t, prefix) {
			n++
		}
	}
	return n
}

// MCPState is how far a declared server got.
type MCPState string

const (
	MCPStateConnected MCPState = "connected"
	// MCPStateConnecting is declared and not tried yet. A real state rather than a spinner: a server's
	// handshake may take thirty seconds, and a list sent meanwhile says so rather than "failed".
	MCPStateConnecting MCPState = "connecting"
	// MCPStateNeedsAuth is an errand rather than a failure: the server speaks OAuth and nobody has signed
	// in yet.
	MCPStateNeedsAuth MCPState = "needs auth"
	MCPStateFailed    MCPState = "failed"
)

// MCPAuth is how a server authenticates: nothing, a token in its shard, an OAuth sign-in, or a
// secret of the permission tree it names.
type MCPAuth string

const (
	MCPAuthNone   MCPAuth = "none"
	MCPAuthToken  MCPAuth = "token"
	MCPAuthOAuth  MCPAuth = "oauth"
	MCPAuthSecret MCPAuth = "secret"
)

// MCPServer is one declared server and what became of it.
type MCPServer struct {
	Name  string   `json:"name"`
	URL   string   `json:"url"`
	State MCPState `json:"state"`
	Tools int      `json:"tools"`          // tools it contributed; 0 unless connected
	Note  string   `json:"note,omitempty"` // why it is not connected, in the words of the log
	Auth  MCPAuth  `json:"auth"`
	// Secret is the alias of the secret it connects with, when Auth is "secret".
	Secret string `json:"secret,omitempty"`
	// NeedsCredential says choosing a secret would let it connect: no token is stored, or the secret
	// it names is gone, may not go to its host, or is not allowed for it.
	NeedsCredential bool `json:"needsCredential,omitempty"`
	// Proposals are target mappings read off the schemas of its tools that map none, for the owner to
	// accept (see TargetProposal).
	Proposals []TargetProposal `json:"proposals,omitempty"`
}

// MCPServers is one entry per DECLARED server, connected or not — a server you configured that did
// not come up is exactly what this list is opened to find, and one that silently omitted it could not
// say so.
func MCPServers(i Installed) []MCPServer {
	inv := i.Inventory()
	return mcpServersOf(inv.MCP, inv.Proposals)
}

func mcpServersOf(status []workspace.MCPStatus, proposals map[string][]workspace.TargetProposal) []MCPServer {
	return items(status, func(s workspace.MCPStatus) MCPServer {
		return MCPServer{
			Name: s.Name, URL: s.URL, State: MCPState(s.State), Tools: s.Tools, Note: s.Note,
			Auth: MCPAuth(s.Auth), Secret: s.Secret, NeedsCredential: s.NeedsCredential,
			Proposals: proposalsOf(proposals[s.Name]),
		}
	})
}
