package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/internal/discovery"
	"github.com/efuturetoday/nocturn/internal/frontmatter"
	"github.com/efuturetoday/nocturn/internal/models"
)

// Discover reads dir/<name>/agent.md for every subdirectory into a Set. A missing dir yields an
// empty Set. A malformed agent.md is SKIPPED with a diagnostic rather than aborting the scan — a
// broken agent's authority is then simply absent (fail-closed), and the other agents still load. A
// duplicate name keeps the first (shadowing). An autonomy: line is reported and otherwise ignored:
// what an agent may ask is its column of the permission tree, where the line was carried over to.
func Discover(dir string, diag *agentkit.Diagnostics) Set {
	set := Set{}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return set
	}
	if err != nil {
		discovery.Diagnose(diag, "agent", "read dir "+dir+": "+err.Error())
		return set
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		a, legacy, err := loadAgent(filepath.Join(dir, e.Name(), "agent.md"))
		if err != nil {
			discovery.Diagnose(diag, "agent:"+e.Name(), err.Error())
			continue
		}
		if a == nil {
			continue // subfolder without an agent.md — not an agent
		}
		// Identity is the folder; a frontmatter name is advisory (mismatch warns, folder wins).
		name, ok := discovery.ResolveName(diag, "agent", e.Name(), a.Name)
		if !ok {
			continue // folder name not a valid identifier
		}
		a.Name = name
		if legacy {
			discovery.Diagnose(diag, "agent:"+a.Name, "autonomy: is no longer read; what the agent may do, and whether it "+
				"asks, is its column of the permission tree (nocturn agent show "+a.Name+"); remove the line")
		}
		if _, dup := set[a.Name]; dup {
			discovery.Diagnose(diag, "agent:"+a.Name, "skipped (duplicate name; first wins)")
			continue
		}
		set[a.Name] = *a
	}
	return set
}

// agentMeta is the YAML head of an agent.md; the markdown body below it is the Instructions.
type agentMeta struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tools       []string `yaml:"tools"`
	When        string   `yaml:"when"`
	Model       string   `yaml:"model"`
	Effort      string   `yaml:"effort"`
	Budget      string   `yaml:"budget"`
	Park        *bool    `yaml:"park"`
	Autonomy    string   `yaml:"autonomy"` // read only to say it is no longer read
}

// parking reads park: — absent is the default by schedule, true always, false never.
func parking(p *bool) Parking {
	switch {
	case p == nil:
		return ParkScheduled
	case *p:
		return ParkAlways
	default:
		return ParkNever
	}
}

// loadAgent parses one agent.md into an Agent, or (nil, nil) if the file is absent. legacy reports an
// autonomy: line, which nothing reads any more.
func loadAgent(path string) (_ *Agent, legacy bool, _ error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// The shared reader, so an agent's frontmatter is split and size-capped exactly like a skill's. A
	// file without one is all instructions. A block that opens and never closes is refused: its tools
	// and budget would otherwise be guessed.
	var fm agentMeta
	body, err := frontmatter.Decode(data, &fm)
	switch {
	case errors.Is(err, frontmatter.ErrUnterminated):
		return nil, false, fmt.Errorf("agent %s: %w", path, err)
	case errors.Is(err, frontmatter.ErrNone):
		body = string(data)
	case err != nil:
		return nil, false, fmt.Errorf("agent %s: %w", path, err)
	}
	// A bad budget is a hard error here so Discover skips the agent fail-closed rather than run it
	// with the wrong bound.
	var budget time.Duration
	if fm.Budget != "" {
		budget, err = time.ParseDuration(fm.Budget)
		if err != nil {
			return nil, false, fmt.Errorf("agent %s: budget %q: %w", path, fm.Budget, err)
		}
	}
	// A misspelled effort is refused for the same reason: a provider would reject it on every run. A
	// model preset is not checked here, because the presets are the daemon's and this package does not
	// know them; a run naming one that does not exist fails with the name in its error.
	effort, err := models.ParseEffort(fm.Effort)
	if err != nil {
		return nil, false, fmt.Errorf("agent %s: %w", path, err)
	}
	// The name is optional here: Discover resolves it (a frontmatter name overrides
	// the folder name, else the folder name is used).
	return &Agent{
		Name:         fm.Name,
		Description:  strings.TrimSpace(fm.Description),
		Instructions: strings.TrimSpace(body),
		Tools:        fm.Tools,
		When:         fm.When,
		Model:        strings.TrimSpace(fm.Model),
		Effort:       effort,
		Budget:       budget,
		Park:         parking(fm.Park),
	}, fm.Autonomy != "", nil
}
