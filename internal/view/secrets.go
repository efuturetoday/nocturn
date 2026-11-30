package view

import "github.com/efuturetoday/nocturn/internal/workspace"

// SecretChoice is a secret a consumer can be given, as a picker lists it (ADR-28): the entries of
// nocturn's own vault and the items of the sources, by alias. Never a value, a username or a note.
type SecretChoice struct {
	// Alias is its name in the permission tree, what a consumer is given: "vault/acme", "portainer-api".
	Alias string `json:"alias"`
	// Type is what it is: value, login, note, …
	Type string `json:"type"`
	// Source is where its value is kept: "vault" for nocturn's own vault, "extension" for an
	// extension's own shard (the vault partitioned by owner), else the name of the source it is an item
	// of.
	Source string `json:"source"`
	// Owner is the extension whose shard keeps it ("fuel-prices"); absent for any other secret.
	Owner string `json:"owner,omitempty"`
	// Label is what a person calls it: what its extension calls a credential ("Tankerkönig API key"),
	// a source item's own name ("Portainer API"); absent for an entry of nocturn's vault.
	Label string `json:"label,omitempty"`
	// Destinations are the exact hosts it may be sent to. A consumer is given it only when its host is
	// one of them.
	Destinations []string `json:"destinations"`
	// Warning is why nothing can use it; absent when it can be used.
	Warning string `json:"warning,omitempty"`
}

// SecretChoices are the secrets a picker offers.
func SecretChoices(in []workspace.SecretChoice) []SecretChoice {
	return items(in, func(c workspace.SecretChoice) SecretChoice {
		return SecretChoice(c)
	})
}
