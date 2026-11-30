package archtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// root is the import path every package of the tree starts with, in every module of go.work.
const root = "github.com/efuturetoday/nocturn"

// pkg is one package as `go list -json` describes it.
type pkg struct {
	ImportPath   string
	Dir          string
	Export       string
	Standard     bool
	GoFiles      []string
	Imports      []string
	TestImports  []string
	XTestImports []string
	Module       *struct{ Path string }
	Error        *struct{ Err string }
}

// ours reports whether the package belongs to the tree, in any of its modules.
func (p *pkg) ours() bool { return p.ImportPath == root || strings.HasPrefix(p.ImportPath, root+"/") }

// short is the import path without the tree's prefix: "internal/serve", "agentkit/gate".
func short(path string) string { return strings.TrimPrefix(strings.TrimPrefix(path, root), "/") }

// tree is the whole tree, loaded once for every test.
type tree struct {
	// pkgs is every package of the tree, by import path.
	pkgs map[string]*pkg
	// all is every package `go list -deps` named, the standard library and third parties included,
	// in dependency order.
	all []*pkg
	// workDir is the directory go.work is in.
	workDir string
}

var (
	loadOnce sync.Once
	loaded   *tree
	loadErr  error
)

// load lists every package of every module in go.work, with export data for type checking.
func load(t *testing.T) *tree {
	t.Helper()
	loadOnce.Do(func() { loaded, loadErr = list() })
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	return loaded
}

func list() (*tree, error) {
	work, err := goCmd("", "env", "GOWORK")
	if err != nil {
		return nil, err
	}
	work = strings.TrimSpace(work)
	if work == "" || work == "off" {
		// Without go.work the agentkit modules are not listed and their rules would pass by looking
		// at nothing.
		return nil, errors.New("archtest needs go.work: GOWORK is " + fmt.Sprintf("%q", work))
	}
	dir := filepath.Dir(work)
	out, err := goCmd(dir, "list", "-e", "-deps", "-export",
		"-json=ImportPath,Dir,Export,Standard,GoFiles,Imports,TestImports,XTestImports,Module,Error",
		root+"/...")
	if err != nil {
		return nil, err
	}
	tr := &tree{pkgs: map[string]*pkg{}, workDir: dir}
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		p := new(pkg)
		if err := dec.Decode(p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		if p.Error != nil {
			return nil, fmt.Errorf("go list %s: %s", p.ImportPath, p.Error.Err)
		}
		tr.all = append(tr.all, p)
		if p.ours() {
			tr.pkgs[p.ImportPath] = p
		}
	}
	return tr, nil
}

func goCmd(dir string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out), nil
}

// checked is the tree type-checked from source, the standard library and third parties from the
// compiler's export data. Every package of the tree is checked once, in dependency order, and handed
// to its importers as checked, so a type means the same object wherever it is seen.
type checked struct {
	fset  *token.FileSet
	pkgs  map[string]*types.Package
	files map[string][]*ast.File
	info  map[string]*types.Info
}

var (
	checkOnce sync.Once
	checkedTr *checked
	checkErr  error
)

func typecheck(t *testing.T) *checked {
	t.Helper()
	tr := load(t)
	checkOnce.Do(func() { checkedTr, checkErr = check(tr) })
	if checkErr != nil {
		t.Fatal(checkErr)
	}
	return checkedTr
}

func check(tr *tree) (*checked, error) {
	c := &checked{
		fset:  token.NewFileSet(),
		pkgs:  map[string]*types.Package{},
		files: map[string][]*ast.File{},
		info:  map[string]*types.Info{},
	}
	exports := map[string]string{}
	for _, p := range tr.all {
		exports[p.ImportPath] = p.Export
	}
	gc := importer.ForCompiler(c.fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok || f == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p, ok := c.pkgs[path]; ok {
			return p, nil
		}
		return gc.Import(path)
	})
	for _, p := range tr.all {
		if !p.ours() {
			continue
		}
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(c.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		info := &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		conf := types.Config{Importer: imp}
		tp, err := conf.Check(p.ImportPath, c.fset, files, info)
		if err != nil {
			return nil, fmt.Errorf("type-checking %s: %w", p.ImportPath, err)
		}
		c.pkgs[p.ImportPath] = tp
		c.files[p.ImportPath] = files
		c.info[p.ImportPath] = info
	}
	return c, nil
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// where is a position as a finding names it: the file relative to go.work's directory, and the line.
func (c *checked) where(workDir string, pos token.Pos) string {
	p := c.fset.Position(pos)
	rel, err := filepath.Rel(workDir, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(rel), p.Line)
}

// allowlist is what already breaks a rule, each with the reason it stands. Used marks the entries a
// run matched; one that matches nothing is stale and fails, so the list only ever shrinks.
type allowlist map[string]string

func (a allowlist) stale(t *testing.T, used map[string]bool) {
	t.Helper()
	for k := range a {
		if !used[k] {
			t.Errorf("allowlisted %q no longer occurs: remove it from the list", k)
		}
	}
}
