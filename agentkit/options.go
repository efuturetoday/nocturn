package agentkit

import "time"

// config is what the options set: everything a Session or a Once run is configured with, and
// nothing it does while running. It is read-only once the options have been applied.
type config struct {
	// What the model is given, each supplied by a function evaluated ONCE PER TURN rather than held
	// as a value. A turn is the right granularity for all three: the tool list goes to the provider at
	// turn start and the model plans against it, so it must not shift underneath a turn in progress —
	// but a consumer whose world changed between two turns (a skill installed, an MCP server
	// connected) should be answered by the very next one, not by the next session.
	//
	// Only the function form is stored, and the value forms below are sugar over it. Holding both a
	// value and a function would mean a precedence rule — "which one wins" — for no gain: a constant
	// is a function that returns the same thing.
	toolsFn    func() ToolSet
	skillsFn   func() SkillSet
	systemFn   func() string
	timeout    time.Duration
	tokenLimit int
	tokenizer  Tokenizer // optional: estimate Step.Tokens when the provider reports none
	// How a turn is answered, asked once per turn like the three above: a consumer whose chat changed
	// its model between two messages is answered by the next one. An Input's own wins over both.
	effortFn func() Effort
	modelFn  func() string
	// media loads an image's bytes for the model; history is how many images of earlier messages a
	// turn sends (the newest), beside all of the turn's own. nil media = only images that already
	// hold their Data are sent.
	media     MediaLoader
	history   int
	maxSteps  int
	maxDepth  int // sub-agent nesting depth cap (top-level only; nested runs inherit)
	maxSpawns int // total sub-agent population cap across the whole tree (top-level only)
	log       Logger
	store     Store  // nil = in-memory only, no persistence
	id        string // transcript key in store
}

// newConfig applies opts over the defaults: a NopLogger and the default step cap.
func newConfig(opts []Option) config {
	c := config{log: NopLogger(), maxSteps: defaultMaxSteps}
	for _, o := range opts {
		o(&c)
	}
	return c
}

// Option configures a Session (or a Once run).
type Option func(*config)

// WithToolsFunc supplies the toolset through a function evaluated once per turn, for a consumer
// whose available tools change over a session's lifetime — an extension installed or removed while
// the conversation is open. The turn boundary is what makes it safe: a turn is handed its set once
// and works with it throughout, so a tool can never vanish between two calls the model already
// planned together, and the next turn simply sees the new world.
func WithToolsFunc(fn func() ToolSet) Option { return func(c *config) { c.toolsFn = fn } }

// WithSkillsFunc is WithToolsFunc for the skill catalog, evaluated on the same boundary.
func WithSkillsFunc(fn func() SkillSet) Option { return func(c *config) { c.skillsFn = fn } }

// WithSystemFunc supplies the system prompt through a function evaluated once per turn, for a prompt
// whose content can change over a session's lifetime (a consumer folding in mutable context). Safe
// because the system message is ephemeral — it is put in front of the durable history for each turn
// rather than stored — so a changed prompt cannot corrupt a persisted transcript.
//
// All three funcs must be safe for concurrent use only insofar as the caller shares one across
// sessions; a single session evaluates it on its own turn goroutine.
func WithSystemFunc(fn func() string) Option { return func(c *config) { c.systemFn = fn } }

// The value forms, sugar over the funcs above: a constant is a function that returns the same thing
// every turn.
func WithTools(t ToolSet) Option    { return WithToolsFunc(func() ToolSet { return t }) }
func WithSkills(sk SkillSet) Option { return WithSkillsFunc(func() SkillSet { return sk }) }
func WithSystem(v string) Option    { return WithSystemFunc(func() string { return v }) }
func WithEffort(e Effort) Option    { return WithEffortFunc(func() Effort { return e }) }
func WithModel(name string) Option  { return WithModelFunc(func() string { return name }) }

// WithEffortFunc supplies the reasoning effort through a function evaluated once per turn, for a
// conversation whose effort is a setting that can change while it is open. The adapter reads the
// result from the turn's ctx (EffortFrom); "" leaves it to the adapter's default, or to an enclosing
// run's effort for a sub-agent.
func WithEffortFunc(fn func() Effort) Option { return func(c *config) { c.effortFn = fn } }

// WithModelFunc supplies the name of the model a turn asks for, evaluated once per turn and carried
// on the turn's ctx (ModelFrom). "" asks for none, which leaves the choice to the LLM, or to an
// enclosing run's for a sub-agent.
func WithModelFunc(fn func() string) Option { return func(c *config) { c.modelFn = fn } }

// WithMedia loads the images a conversation carries for the model through load, keyed by each
// image's Ref. A turn sends every image of its own input and, of the earlier messages, the newest
// history ones; an older image is not sent, and the model sees an ImageNote where it stood. A loader
// that fails on an earlier image costs that image the same way and is logged; one that fails on the
// turn's own input fails the turn, since that is the picture the person is asking about. Recordings
// are loaded by the same rule, counted apart: the turn's own and the newest history earlier ones, the
// rest shown as their transcript or an AudioNote (an adapter whose model hears none drops them all,
// NoAudio). A negative history is 0.
func WithMedia(load MediaLoader, history int) Option {
	return func(c *config) { c.media, c.history = load, max(history, 0) }
}

func WithLogger(l Logger) Option {
	return func(c *config) {
		if l != nil {
			c.log = l
		}
	}
}

// WithStore persists this session's transcript under id: history is loaded from the store when the
// session is built and saved after each turn. Without it a session is in-memory only. Multiplexing
// many sessions and evicting idle ones is the CONSUMER's concern (its own map[id]*Session + policy)
// — the library owns no live-session lifecycle.
func WithStore(store Store, id string) Option {
	return func(c *config) { c.store, c.id = store, id }
}

// The three runaway-loop guards — one per stop dimension, named unambiguously (no bare "Budget"):
// rounds, wall-clock, tokens. Any turn stops on whichever trips first.

// WithMaxSteps caps model round-trips per turn (0 = a sensible default).
func WithMaxSteps(n int) Option { return func(c *config) { c.maxSteps = n } }

// WithTimeout caps wall-clock per turn. It is PAUSABLE — time spent waiting on out-of-band approval
// does not count (see withTimeout). 0 = none.
func WithTimeout(d time.Duration) Option { return func(c *config) { c.timeout = d } }

// WithTokenLimit caps the turn's cumulative BILLED tokens (sum of every round-trip's prompt +
// completion). Reactive: the loop checks the running total after each round-trip and stops with
// ErrTokenLimit before the next. 0 = none. The count comes from the provider response; if the
// provider omits it, configure WithTokenizer to fall back to an estimate. (max_tokens, the
// per-response output cap, is a separate adapter option.)
func WithTokenLimit(n int) Option { return func(c *config) { c.tokenLimit = n } }

// WithTokenizer sets a fallback tokenizer to ESTIMATE a round-trip's tokens at the model boundary
// (the conversation sent in, the step returned out) when the provider reports no usage — so
// WithTokenLimit and the [tokens] readout still work against endpoints that omit it. When the
// provider returns usage, that exact count wins and the tokenizer is unused. Estimation is
// approximate; exact billing is the provider's usage.
func WithTokenizer(t Tokenizer) Option { return func(c *config) { c.tokenizer = t } }

// Sub-agent spawn guards — bound a nested AgentTool tree. Depth alone is insufficient (a
// depth-capped tree can still fan out), so cap both, and the inherited shared token/time budget caps
// the tree's total cost regardless of shape. Set at the top level; nested runs inherit.

// WithMaxDepth caps how deep AgentTool spawns may nest (0 = a sensible default). A spawn past it is
// refused with ErrMaxDepth, surfaced to the model as the tool result.
func WithMaxDepth(n int) Option { return func(c *config) { c.maxDepth = n } }

// WithMaxSpawns caps the TOTAL number of sub-agents spawned across the whole tree (0 = a sensible
// default) — the population guard depth cannot provide. Exceeding it refuses with ErrMaxSpawns.
func WithMaxSpawns(n int) Option { return func(c *config) { c.maxSpawns = n } }
