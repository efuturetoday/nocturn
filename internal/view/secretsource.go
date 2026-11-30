package view

import (
	"maps"
	"time"

	"github.com/efuturetoday/nocturn/internal/form"
	"github.com/efuturetoday/nocturn/internal/secret/provider"
	"github.com/efuturetoday/nocturn/internal/workspace"
)

// SecretSourceState is how a secret source fares: connected (unlocked and synced), locked (not
// unlocked: not tried yet, credentials missing, or a master password that opens nothing), rejected
// (the server refused the API key) or error (anything else, the server unreachable among it).
type SecretSourceState string

const (
	SecretSourceStateConnected SecretSourceState = "connected"
	SecretSourceStateLocked    SecretSourceState = "locked"
	SecretSourceStateRejected  SecretSourceState = "rejected"
	SecretSourceStateError     SecretSourceState = "error"
)

// SecretSource is a password store the workspace mirrors into its permission tree (ADR-28): its
// settings and how it fares. Its credentials are never in it, only whether all of them are stored.
type SecretSource struct {
	// Name is the owner's name for it, unique in the workspace ("vault-home"; "bitwarden" for one
	// configured before sources had names): the prefix of its items' references and what remove, sync
	// and a replacing add name it by.
	Name string `json:"name"`
	// Type names its provider (SourceProvider.Type), "bitwarden" for a Vaultwarden or Bitwarden.
	Type string `json:"type"`
	// Settings are its values of its provider's settings form, by property name; an empty one is
	// absent.
	Settings map[string]string `json:"settings"`
	// SyncSeconds is how often it is synced.
	SyncSeconds int `json:"syncSeconds"`
	// Credentials says every credential its provider needs is stored; a source without them cannot
	// unlock.
	Credentials bool              `json:"credentials"`
	State       SecretSourceState `json:"state"`
	// Reason is why it is not connected, in the daemon's words with the credentials taken out.
	Reason string `json:"reason,omitempty"`
	// LastSync is when its items were last listed or found unchanged, RFC3339; absent before.
	LastSync string `json:"lastSync,omitempty"`
	// Items is how many items its last listing had; Secrets how many of its items have a node's name.
	Items   int `json:"items"`
	Secrets int `json:"secrets"`
	// Skipped is the items it could not read; they keep their names and rules until it can.
	Skipped []SecretSkipped `json:"skipped,omitempty"`
	// Syncing is set while a sync is talking to the server.
	Syncing bool `json:"syncing,omitempty"`
}

// SecretSkipped is an item of a source that could not be read: its id in the store, and why.
type SecretSkipped struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// SecretSources is the configured sources, in the order they were added.
func SecretSources(reports []workspace.SourceReport) []SecretSource {
	return items(reports, func(r workspace.SourceReport) SecretSource {
		settings := maps.Clone(r.Settings)
		if settings == nil {
			settings = map[string]string{}
		}
		s := SecretSource{
			Name: r.Name, Type: r.Type, Settings: settings,
			SyncSeconds: int(r.SyncEvery / time.Second), Credentials: r.Complete(),
			State: SecretSourceState(r.State), Reason: r.Reason, Items: r.Items, Secrets: r.Aliases,
			Syncing: r.Syncing,
		}
		if !r.Synced.IsZero() {
			s.LastSync = r.Synced.Format(time.RFC3339)
		}
		for _, sk := range r.Skipped {
			s.Skipped = append(s.Skipped, SecretSkipped{ID: sk.ID, Reason: sk.Reason})
		}
		return s
	})
}

// SourceProvider is a kind of password store a source can be (internal/secret/provider): what it is
// called and the two forms a source of it is added with. A surface draws them; it names no provider
// itself.
type SourceProvider struct {
	// Type is what a source of it names it by ("bitwarden"); Title what people call it ("Vaultwarden").
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Settings is the form of a source's settings, nothing secret in it: shown, edited and sent over
	// any connection.
	Settings form.Schema `json:"settings"`
	// Credentials is the form of what logs nocturn in, every field required: written once over a
	// private connection only, kept in the vault, never shown again.
	Credentials form.Schema `json:"credentials"`
	// Pinned names the settings the credentials were issued for: changing one is Replace credentials.
	Pinned []string `json:"pinned,omitempty"`
	// NameFrom names the settings a new source's offered name is made of, in order: a uri setting by
	// its host's first label, any other by its text, each lower-cased with hyphens between words.
	NameFrom []string `json:"nameFrom,omitempty"`
}

// SourceProviders is every provider, in the order a surface offers them.
func SourceProviders() []SourceProvider {
	return items(provider.All(), func(p provider.Provider) SourceProvider {
		return SourceProvider{
			Type: p.Type, Title: p.Title, Description: p.Description, Settings: p.Settings,
			Credentials: p.Credentials, Pinned: p.Pinned, NameFrom: p.NameFrom,
		}
	})
}
