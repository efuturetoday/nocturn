package archtest

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// TestPortsAsserted: every named type of the tree that implements an exported interface of the tree
// says so at compile time (`var _ Port = (*Impl)(nil)`, conventions.md), so a port that grows a
// method breaks its adapter where the adapter is, not where it is wired. An assert of a wider
// interface covers the narrower ones it implements. A closed sum (an interface with an unexported
// method) has variants, not implementations, and is left out.
func TestPortsAsserted(t *testing.T) {
	c := typecheck(t)
	asserts := c.asserts()
	ifaces, named := c.ports()
	if len(ifaces) < 20 || len(asserts) < 20 {
		t.Fatalf("found %d ports and %d asserts: the sweep is not looking", len(ifaces), len(asserts))
	}
	used := map[string]bool{}
	for _, i := range ifaces {
		iface := i.Type().Underlying().(*types.Interface)
		for _, n := range named {
			if !types.Implements(n.Type(), iface) && !types.Implements(types.NewPointer(n.Type()), iface) {
				continue
			}
			if covered(asserts[n], iface) {
				continue
			}
			key := short(types.TypeString(n.Type(), nil)) + " as " + short(i.Type().String())
			if _, ok := unasserted[key]; ok {
				used[key] = true
				continue
			}
			t.Errorf("%s implements %s and nothing asserts it: add var _ %s = (*%s)(nil) beside the type",
				short(types.TypeString(n.Type(), nil)), short(i.Type().String()), i.Name(), n.Name())
		}
	}
	unasserted.stale(t, used)
}

// unasserted is the implementations that carry no assert on purpose, "<type> as <interface>".
var unasserted = allowlist{
	"internal/inbox.Box as internal/inbox.Source":     "accidental: a Box gathers sources and is never registered as one",
	"internal/chat.Manager as internal/wake.Sessions": "accidental: wake reaches the managers through workspace.sessionRouter, never a Manager",
	"internal/work.Store as internal/inbox.Marker":    "accidental: the inbox reaches the store through view.poppedWork, never as a Marker",
}

// portFiles are the files where a surface names its roles on a workspace and asserts the concrete
// type plays them. Anywhere else in a surface, *workspace.Workspace is only passed along.
var portFiles = map[string]string{
	"internal/serve": "ports.go",
	"internal/tui":   "workspace.go",
	"internal/view":  "roles.go",
}

// workspaceReach is what a surface reaches on the concrete workspace today outside its port file,
// "<file>: <selector>", and why.
var workspaceReach = allowlist{}

// TestSurfacesReachAWorkspaceThroughTheirRoles: serve, tui and view call a workspace through the
// narrow interfaces they declare (ports.go, workspace.go, roles.go), never through the concrete type,
// so what a handler depends on is in its signature and the rest of the workspace can change without
// them noticing (ADR-13, ADR-26). A *workspace.Workspace may be handed on; calling a method or reading
// a field of one is the violation.
func TestSurfacesReachAWorkspaceThroughTheirRoles(t *testing.T) {
	c := typecheck(t)
	tr := load(t)
	ws := c.pkgs[root+"/internal/workspace"].Scope().Lookup("Workspace")
	if ws == nil {
		t.Fatal("internal/workspace.Workspace not found")
	}
	used := map[string]bool{}
	for surface, port := range portFiles {
		if _, ok := c.pkgs[root+"/"+surface]; !ok {
			t.Fatalf("%s not checked", surface)
		}
		for path, info := range c.info {
			if !under(short(path), surface) {
				continue
			}
			for sel, s := range info.Selections {
				n, ok := deref(s.Recv()).(*types.Named)
				if !ok || n.Obj() != ws {
					continue
				}
				where := c.where(tr.workDir, sel.Pos())
				file, _, _ := strings.Cut(where, ":")
				if file == surface+"/"+port {
					continue
				}
				key := file + ": " + sel.Sel.Name
				if _, ok := workspaceReach[key]; ok {
					used[key] = true
					continue
				}
				t.Errorf("%s calls %s on the concrete *workspace.Workspace: name it in a role in %s/%s",
					where, sel.Sel.Name, surface, port)
			}
		}
	}
	workspaceReach.stale(t, used)
}

// asserts collects what pins a named type to an interface at compile time: every `var _ I = v` of
// the tree, and every function that returns the type as the interface (a constructor that returns
// the port is its assert). Per named type, the interfaces it is pinned to.
func (c *checked) asserts() map[*types.TypeName][]*types.Interface {
	out := map[*types.TypeName][]*types.Interface{}
	pin := func(t types.Type, iface *types.Interface) {
		if n, ok := deref(t).(*types.Named); ok {
			out[n.Obj()] = append(out[n.Obj()], iface)
		}
	}
	for path, files := range c.files {
		info := c.info[path]
		for _, f := range files {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok {
					c.returned(info, fn, pin)
					continue
				}
				g, ok := d.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, s := range g.Specs {
					vs, ok := s.(*ast.ValueSpec)
					if !ok || vs.Type == nil || len(vs.Names) != len(vs.Values) {
						continue
					}
					iface, ok := info.Types[vs.Type].Type.Underlying().(*types.Interface)
					if !ok {
						continue
					}
					for k, name := range vs.Names {
						if name.Name != "_" {
							continue
						}
						pin(info.Types[vs.Values[k]].Type, iface)
					}
				}
			}
		}
	}
	return out
}

// returned pins the concrete type of every result fn returns as an interface.
func (c *checked) returned(info *types.Info, fn *ast.FuncDecl, pin func(types.Type, *types.Interface)) {
	if fn.Body == nil || fn.Type.Results == nil {
		return
	}
	var results []types.Type
	for _, field := range fn.Type.Results.List {
		t := info.Types[field.Type].Type
		for range max(1, len(field.Names)) {
			results = append(results, t)
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false // a closure's returns are its own
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != len(results) {
			return true
		}
		for k, r := range ret.Results {
			if iface, ok := results[k].Underlying().(*types.Interface); ok {
				pin(info.Types[r].Type, iface)
			}
		}
		return true
	})
}

// ports is every exported, open interface of the tree with a method, and every named non-generic,
// non-interface type, both sorted by name so findings come in a stable order.
func (c *checked) ports() (ifaces, named []*types.TypeName) {
	for _, p := range c.pkgs {
		for _, name := range p.Scope().Names() {
			tn, ok := p.Scope().Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
				if tn.Exported() && iface.NumMethods() > 0 && !sealed(iface) && !iface.IsComparable() {
					ifaces = append(ifaces, tn)
				}
				continue
			}
			if n, ok := tn.Type().(*types.Named); ok && n.TypeParams() == nil {
				named = append(named, tn)
			}
		}
	}
	byName := func(a, b *types.TypeName) int { return strings.Compare(a.Type().String(), b.Type().String()) }
	slices.SortFunc(ifaces, byName)
	slices.SortFunc(named, byName)
	return ifaces, named
}

// covered reports whether one of the asserted interfaces implies iface.
func covered(asserted []*types.Interface, iface *types.Interface) bool {
	return slices.ContainsFunc(asserted, func(a *types.Interface) bool { return types.Implements(a, iface) })
}

func deref(t types.Type) types.Type {
	if p, ok := t.(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// sealed reports whether an interface has an unexported method: a closed sum, whose variants are
// not implementations of a port.
func sealed(i *types.Interface) bool {
	for m := range i.Methods() {
		if !m.Exported() {
			return true
		}
	}
	return false
}
