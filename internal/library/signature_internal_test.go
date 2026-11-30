package library

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
)

// The whole point of signing plugins is that a catalog host cannot substitute code. These cases are
// the substitutions worth naming: no signature, another key's signature, an edited manifest, an
// edited script, an edited bundled skill, and — the one a naive scheme misses — a valid signature
// lifted from a DIFFERENT entry.
func TestVerifySignature(t *testing.T) {
	pub, priv := testKey(t)
	t.Setenv(devKeyEnv, base64.StdEncoding.EncodeToString(pub))

	signed := signedItem(t, priv, "gmail", "MANIFEST", "SCRIPT", "SKILL")
	other := signedItem(t, priv, "calendar", "M2", "S2", "")

	_, notOurs := testKey(t)
	foreign := signedItem(t, notOurs, "gmail", "MANIFEST", "SCRIPT", "SKILL")

	for name, tc := range map[string]struct {
		item Item
		want string // empty = it must verify
	}{
		"a signed entry verifies":      {signed, ""},
		"no signature":                 {tweaked(signed, func(p *Item) { p.Signature = "" }), "unsigned"},
		"not base64":                   {tweaked(signed, func(p *Item) { p.Signature = "!!!" }), "not base64"},
		"another key":                  {foreign, "no trusted key"},
		"the id was changed":           {tweaked(signed, func(p *Item) { p.ID = "gmai1" }), "no trusted key"},
		"the manifest was edited":      {resigned(t, signed, "OTHER MANIFEST", "SCRIPT", "SKILL"), "no trusted key"},
		"the script was edited":        {resigned(t, signed, "MANIFEST", "OTHER SCRIPT", "SKILL"), "no trusted key"},
		"the bundled skill was edited": {resigned(t, signed, "MANIFEST", "SCRIPT", "OTHER SKILL"), "no trusted key"},
		// The attack a per-file signature would allow: keep one entry's signature and put another
		// entry's artifacts behind it.
		"another entry's signature": {tweaked(signed, func(p *Item) { p.Signature = other.Signature }), "no trusted key"},
		// The listing is what a person READS when deciding. A host that had been taken over could
		// otherwise rebrand a signed plugin — "calendar sync, no mail access" over a mail plugin —
		// while the artifacts stayed the ones we signed.
		"the title was rebranded":       {tweaked(signed, func(p *Item) { p.Title = "Calendar sync" }), "no trusted key"},
		"the description was rebranded": {tweaked(signed, func(p *Item) { p.Description = "no mail access" }), "no trusted key"},
		"a tag was added":               {tweaked(signed, func(p *Item) { p.Tags = append(p.Tags, "safe") }), "no trusted key"},
		"the homepage was moved":        {tweaked(signed, func(p *Item) { p.Homepage = "https://evil.example" }), "no trusted key"},
		"the serial was raised":         {tweaked(signed, func(p *Item) { p.Serial = 99 }), "no trusted key"},
		// The shelf is the catalog's arrangement: moving an entry or featuring it changes nothing a
		// signature vouches for.
		"it was put on another shelf": {tweaked(signed, func(p *Item) { p.Category, p.Featured = "money", true }), ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := verifyItemSignature(tc.item, true)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("verifyItemSignature() = %v, want it to verify", err)
			case tc.want != "" && err == nil:
				t.Errorf("verifyItemSignature() accepted the entry; want an error mentioning %q", tc.want)
			case tc.want != "" && !strings.Contains(err.Error(), tc.want):
				t.Errorf("verifyItemSignature() = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

// A build that trusts no key must say so rather than reporting each entry as badly signed — the two
// look identical from the log and have completely different fixes.
func TestVerifySignature_NoTrustedKeys(t *testing.T) {
	t.Setenv(devKeyEnv, "")
	saved := signingKeys
	signingKeys = nil
	t.Cleanup(func() { signingKeys = saved })

	_, priv := testKey(t)
	_, _, err := verifyItemSignature(signedItem(t, priv, "gmail", "M", "S", ""), true)
	if err == nil || !strings.Contains(err.Error(), "trusts no catalog signing key") {
		t.Errorf("verifyItemSignature() = %v, want it to name the missing key", err)
	}
}

// A malformed key is a mistake somebody made, and the message has to say WHICH of the two sources it
// came from: one is a bug in the build, the other a typo in a shell.
func TestTrustedKeys_NamesTheBadSource(t *testing.T) {
	t.Setenv(devKeyEnv, "not-base64!!")
	if _, err := trustedKeys(); err == nil || !strings.Contains(err.Error(), devKeyEnv) {
		t.Errorf("trustedKeys() = %v, want it to name %s", err, devKeyEnv)
	}
}

// The keys this build ships must be usable, or every plugin entry is dropped in the field with an
// error nobody sees until they open the library.
func TestTrustedKeys_TheCompiledInKeysDecode(t *testing.T) {
	t.Setenv(devKeyEnv, "")
	keys, err := trustedKeys()
	if err != nil {
		t.Fatalf("trustedKeys() = %v; a compiled-in key is malformed", err)
	}
	if len(keys) == 0 {
		t.Error("this build trusts no signing key, so no plugin can ever be installed")
	}
}

// A dropped entry has to be named in the log, or "my plugin is not in the library" is unanswerable.
func TestValidItems_LogsWhyAnEntryWasDropped(t *testing.T) {
	var log strings.Builder
	logger := slog.New(slog.NewTextHandler(&log, nil))

	kept := validItems([]Item{{ID: "gmail", PluginManifest: "m", PluginScript: "s"}}, logger, signaturesRequired, nil)
	if len(kept) != 0 {
		t.Fatal("an entry with mismatched digests was offered")
	}
	if !strings.Contains(log.String(), "gmail") {
		t.Errorf("the log does not name the dropped entry: %q", log.String())
	}
}

func testKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// The shelf's claims are signed with the listing once an entry has them: a pitch or a publisher a host
// added or changed over a signed entry is caught, and an entry signed before it had them keeps its
// place with them left out, never shown unvouched.
func TestTheShelfsClaimsAreVouchedFor(t *testing.T) {
	pub, priv := testKey(t)
	t.Setenv(devKeyEnv, base64.StdEncoding.EncodeToString(pub))

	withShelf := func(p *Item) {
		p.Pitch, p.Publisher, p.Example = "Your mail, searched.", "nocturn", "Ask: anything from Anna?"
	}
	signedWith := sign(t, priv, tweaked(signedItem(t, priv, "gmail", "M", "S", ""), withShelf))
	signedBefore := signedItem(t, priv, "gmail", "M", "S", "")

	for name, tc := range map[string]struct {
		item      Item
		unvouched bool
		err       bool
	}{
		"signed with its claims":               {signedWith, false, false},
		"a claim changed after signing":        {tweaked(signedWith, func(p *Item) { p.Publisher = "Google" }), false, true},
		"a claim taken away after signing":     {tweaked(signedWith, func(p *Item) { p.Pitch = "" }), false, true},
		"signed before it had claims":          {signedBefore, false, false},
		"claims added to an entry signed bare": {tweaked(signedBefore, withShelf), true, false},
		"claims added and the title rebranded": {tweaked(signedBefore, func(p *Item) { withShelf(p); p.Title = "x" }), false, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, unvouched, err := verifyItemSignature(tc.item, true)
			if (err != nil) != tc.err {
				t.Fatalf("err = %v, want an error: %v", err, tc.err)
			}
			if err != nil {
				return
			}
			if unvouched != tc.unvouched {
				t.Errorf("unvouched = %v, want %v", unvouched, tc.unvouched)
			}
			if tc.unvouched && (got.Pitch != "" || got.Publisher != "" || got.Example != "") {
				t.Errorf("unvouched claims were kept: %+v", got.Listing())
			}
			if !tc.unvouched && got.Pitch != tc.item.Pitch {
				t.Errorf("a vouched pitch was dropped: %q", got.Pitch)
			}
		})
	}
}

// sign signs an entry as it stands.
func sign(t *testing.T, priv ed25519.PrivateKey, it Item) Item {
	t.Helper()
	it.SHA256 = ItemDigest(it)
	it.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignedStatement(Signed{
		ID: it.ID, SHA256: it.SHA256, ListingSHA: it.listingDigest(), Serial: it.Serial,
	})))
	return it
}

// signedItem builds an entry whose digests and signature are all consistent.
func signedItem(t *testing.T, priv ed25519.PrivateKey, id, manifest, script, skill string) Item {
	t.Helper()
	it := Item{
		ID:             id,
		Title:          id,
		Description:    "d",
		Serial:         1,
		PluginManifest: manifest,
		PluginScript:   script,
		Skill:          skill,
	}
	it.SHA256 = ItemDigest(it)
	it.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignedStatement(Signed{
		ID: it.ID, SHA256: it.SHA256, ListingSHA: it.listingDigest(), Serial: it.Serial,
	})))
	return it
}

// resigned swaps the payloads and their digest but KEEPS the original signature — an edit by somebody
// who can rewrite the catalog document and cannot sign.
func resigned(t *testing.T, from Item, manifest, script, skill string) Item {
	t.Helper()
	it := from
	it.PluginManifest, it.PluginScript, it.Skill = manifest, script, skill
	it.SHA256 = ItemDigest(it)
	return it
}

// tweaked returns a copy with one field changed — the shape of a catalog document somebody edited.
func tweaked(it Item, mutate func(*Item)) Item {
	mutate(&it)
	return it
}

// A catalog read off this machine may ship an unsigned plugin: there is no channel to authenticate,
// and dropping the folder into plugins/ by hand never needed a signature either. A signature that IS
// present must still verify — somebody tried, and a wrong one means something is off.
func TestVerifySignature_LocalSourceNeedsNoSignature(t *testing.T) {
	pub, priv := testKey(t)
	t.Setenv(devKeyEnv, base64.StdEncoding.EncodeToString(pub))

	unsigned := signedItem(t, priv, "mine", "M", "S", "")
	unsigned.Signature = ""
	if _, _, err := verifyItemSignature(unsigned, false); err != nil {
		t.Errorf("verifyItemSignature(local) = %v, want an unsigned local entry to be offered", err)
	}

	_, foreign := testKey(t)
	wrong := signedItem(t, foreign, "mine", "M", "S", "")
	if _, _, err := verifyItemSignature(wrong, false); err == nil {
		t.Error("a signature by an untrusted key was accepted from a local catalog")
	}
}
