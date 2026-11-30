package oauth

import (
	"encoding/json"

	"golang.org/x/oauth2"
)

// recordSuffix names the sibling key holding a provider's resolved Record, next to its token — so a
// refreshing source can be rebuilt at start without running discovery again.
const recordSuffix = ".provider"

// TokenStore reads and persists a credential by its logical, owner-namespaced secret name. OAuth
// addresses credentials by identity, never by where they are kept: extension.ShardTokens keeps each
// in its owner's folder shard, and another store (an external vault) would satisfy the same seam.
type TokenStore interface {
	Get(secretName string) ([]byte, bool)
	Set(secretName string, value []byte) error
}

// Record is the resolved OAuth configuration a refreshing source needs: the endpoints (discovered or
// declared), the client (registered, declared or supplied by a person), the RFC 8707 resource, and the
// scopes. It is stored beside the token (StoreRecord) for a provider whose configuration is not in a
// manifest the daemon reads anyway.
type Record struct {
	AuthURL      string   `json:"auth_url"`
	TokenURL     string   `json:"token_url"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitempty"`
	Resource     string   `json:"resource,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
}

// StoreToken persists tok as JSON under secretName.
func StoreToken(tokens TokenStore, secretName string, tok *oauth2.Token) error {
	b, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	return tokens.Set(secretName, b)
}

// LoadToken reads the token stored under secretName; ok is false when there is none or it does not
// parse.
func LoadToken(tokens TokenStore, secretName string) (*oauth2.Token, bool) {
	raw, ok := tokens.Get(secretName)
	if !ok {
		return nil, false
	}
	var tok oauth2.Token
	if json.Unmarshal(raw, &tok) != nil {
		return nil, false
	}
	return &tok, true
}

// StoreRecord persists rec beside the token stored under secretName.
func StoreRecord(tokens TokenStore, secretName string, rec Record) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return tokens.Set(secretName+recordSuffix, b)
}

// LoadRecord reads the Record stored beside secretName's token; ok is false when there is none.
func LoadRecord(tokens TokenStore, secretName string) (Record, bool) {
	raw, ok := tokens.Get(secretName + recordSuffix)
	if !ok {
		return Record{}, false
	}
	var rec Record
	if json.Unmarshal(raw, &rec) != nil {
		return Record{}, false
	}
	return rec, true
}

// ChooseClient decides which OAuth client a provider authorizes and refreshes with, starting from the
// Record its declaration gives (declared). The ENDPOINTS always stay the declared ones: where a
// credential is sent is not something a stored blob may move. The client is chosen in the order a
// person arrives at it:
//
//  1. clientID, when given: typing one is how somebody replaces a client that was rotated or wrong.
//     Its secret follows it — replacing the client replaces both, and carrying the old secret under a
//     new id would authenticate as neither. The same id again with no secret keeps the stored secret.
//  2. a client stored beside the token by an earlier authorization, so re-authorizing (and every
//     refresh) does not need the id again. A stored record without a client id changes nothing.
//  3. the declared client.
//
// The result may still have no client id; whoever needs one says so (a declaration for a provider
// with restricted scopes cannot ship a shared client, so a person supplies theirs once).
func ChooseClient(declared Record, tokens TokenStore, secretName, clientID, clientSecret string) Record {
	rec := declared
	if stored, ok := LoadRecord(tokens, secretName); ok && stored.ClientID != "" {
		rec.ClientID, rec.ClientSecret = stored.ClientID, stored.ClientSecret
	}
	if clientID != "" {
		if clientID != rec.ClientID || clientSecret != "" {
			rec.ClientSecret = clientSecret
		}
		rec.ClientID = clientID
	}
	return rec
}
