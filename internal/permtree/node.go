package permtree

import (
	"errors"
	"path"
	"strings"
)

// The five sources a node's ID starts with.
const (
	GroupBuiltin = "builtin"
	GroupPlugin  = "plugin"
	GroupMCP     = "mcp"
	GroupSecret  = "secret"
	// GroupProfile holds one node per field of the household profile ("profile/places"): what an
	// extension's own code may be handed of it is its column there.
	GroupProfile = "profile"
)

// Node is a leaf of the tree: a tool, a secret, or a field of the household profile. Its ID is a path whose first segment is its source
// ("builtin/http_read", "plugin/weather/forecast", "mcp/portainer/deploy_stack",
// "secret/portainer-api", "secret/vault/api-key"); every prefix of it is a group node, which rules may
// sit on as well.
type Node struct {
	ID string `json:"id"`
	// Target is the type of a tool's target argument; "" is a tool without a mapping, whose Allow is
	// a blank cheque. A secret has none.
	Target TargetType `json:"target,omitempty"`
	// From is a secret's source ("vault:…", "bitwarden:…"), shown, never resolved here.
	From string `json:"from,omitempty"`
	// Destinations are the hosts a secret may be sent to, matched exactly (case folded). A secret
	// without one cannot be used.
	Destinations []string `json:"destinations,omitempty"`
}

// Secret reports whether the node is a secret rather than a tool.
func (n Node) Secret() bool { return isSecret(n.ID) }

// Validate refuses a malformed ID, an unknown target type, a secret with a target type and a tool
// with a secret's fields.
func (n Node) Validate() error {
	if err := validNodeID(n.ID); err != nil {
		return err
	}
	if err := n.Target.Validate(); err != nil {
		return err
	}
	switch {
	case !strings.Contains(n.ID, "/"):
		return errorf("%s: a node sits under its source", n.ID)
	case n.Secret() && n.Target != "":
		return errorf("%s: a secret has no target type", n.ID)
	case !n.Secret() && (n.From != "" || len(n.Destinations) > 0):
		return errorf("%s: only a secret has a source and destinations", n.ID)
	}
	for _, d := range n.Destinations {
		if !validName(d) || strings.ContainsAny(d, "*?[") {
			return errorf("%s: destination %q is not one exact host", n.ID, d)
		}
	}
	return nil
}

// sends reports whether every host is one of the secret's destinations, exactly. None is not enough.
func (n Node) sends(hosts []string) bool {
	if len(hosts) == 0 {
		return false
	}
	for _, h := range hosts {
		ok := false
		for _, d := range n.Destinations {
			ok = ok || strings.EqualFold(d, h)
		}
		if !ok {
			return false
		}
	}
	return true
}

// validNodeID accepts a node or group ID: a known source, then segments that are neither empty nor
// "." or "..", with no space or control characters.
func validNodeID(id string) error {
	if id == "" {
		return errors.New("permtree: a rule or node without a node")
	}
	segs := strings.Split(id, "/")
	switch segs[0] {
	case GroupBuiltin, GroupPlugin, GroupMCP, GroupSecret, GroupProfile:
	default:
		return errorf("node %q: unknown source %q", id, segs[0])
	}
	for _, s := range segs[1:] {
		if s == "." || s == ".." || !validName(s) {
			return errorf("node %q: bad segment %q", id, s)
		}
	}
	return nil
}

func isSecret(id string) bool { return strings.HasPrefix(id, GroupSecret+"/") }

// parent is the group above a node or group, "" above a source.
func parent(id string) string {
	if p := path.Dir(id); p != "." {
		return p
	}
	return ""
}
