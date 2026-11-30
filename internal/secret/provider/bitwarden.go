package provider

import (
	"context"

	"github.com/efuturetoday/nocturn/internal/form"
	"github.com/efuturetoday/nocturn/internal/secret"
	bw "github.com/efuturetoday/nocturn/internal/secret/bitwarden"
)

// bitwarden mirrors one collection of a Vaultwarden or Bitwarden server, read with a user of its own
// (internal/secret/bitwarden). Its credentials are the account's personal API key, its email (the
// KDF's salt) and its master password; its settings the server, the collection and, where the
// collection's name is not unique, the organisation. The credentials were issued for the server, so
// a new server needs them again.
var bitwarden = Provider{
	Type:        "bitwarden",
	Title:       "Vaultwarden",
	Description: "One collection of a Vaultwarden or Bitwarden server; every item in it becomes a secret.",
	Settings: form.Schema{
		Type: "object",
		Properties: map[string]form.Property{
			"url": {
				Type: form.TypeString, Format: form.FormatURI, Title: "Server",
				Description: "https, or http to this machine only: the credentials cross it.",
			},
			"collection": {
				Type: form.TypeString, Title: "Collection", MaxLength: 200,
				Description: "Its name or id. Every item in it becomes a secret.",
			},
			"organization": {
				Type: form.TypeString, Title: "Organisation", MaxLength: 200,
				Description: "Only when the collection's name is not unique across your organisations.",
			},
		},
		Required: []string{"url", "collection"},
		Order:    []string{"url", "collection", "organization"},
	},
	Credentials: form.Schema{
		Type: "object",
		Properties: map[string]form.Property{
			"client_id": {
				Type: form.TypeString, Title: "API key client ID",
				Description: "user.… — web vault → Settings → Security → Keys → View API key.",
			},
			"client_secret": {Type: form.TypeString, Title: "API key client secret"},
			"email":         {Type: form.TypeString, Title: "Account email"},
			"master_password": {
				Type: form.TypeString, Title: "Master password",
				Description: "Give nocturn a user of its own, with read access to this one collection.",
			},
		},
		Required: []string{"client_id", "client_secret", "email", "master_password"},
		Order:    []string{"client_id", "client_secret", "email", "master_password"},
	},
	Pinned:   []string{"url"},
	NameFrom: []string{"url", "collection"},
	Check:    func(s map[string]string) error { return bw.CheckURL(s["url"]) },
	Open: func(ctx context.Context, o Opening) (secret.Mirror, error) {
		cfg := bw.Config{
			URL: o.Settings["url"], Collection: o.Settings["collection"], Organization: o.Settings["organization"],
			ClientID: o.Credentials["client_id"], ClientSecret: o.Credentials["client_secret"],
			Email: o.Credentials["email"], MasterPassword: o.Credentials["master_password"],
		}
		c, err := bw.Open(ctx, cfg, bw.WithName(o.Name), bw.WithLogger(o.Log))
		if err != nil {
			return nil, err // not a nil *Client in an interface that is not nil
		}
		return c, nil
	},
}
