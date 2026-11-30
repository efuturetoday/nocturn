package library

import (
	"encoding/json"

	"github.com/efuturetoday/nocturn/internal/extension"
	"github.com/efuturetoday/nocturn/internal/mcp"
	"github.com/efuturetoday/nocturn/internal/plugin"
)

// Payloads lists what this entry brings, in a fixed order: skill, plugin, mcp.
func (it Item) Payloads() []extension.Payload {
	var out []extension.Payload
	for _, p := range []extension.Payload{extension.PayloadSkill, extension.PayloadPlugin, extension.PayloadMCP} {
		if it.Carries(p) {
			out = append(out, p)
		}
	}
	return out
}

// Package is the entry as an installable package: one folder with everything it carries, so an
// integration that brings a server and the instructions for it lands as ONE extension with one owner
// and one credential.
func (it Item) Package() extension.Package {
	return extension.Package{
		Name:           it.ID,
		Manifest:       it.Manifest,
		Skill:          it.Skill,
		PluginManifest: it.PluginManifest,
		PluginScript:   it.PluginScript,
		MCP:            it.MCP,
	}
}

// Summary is what an entry would ask for and do, read from its declarations, so a client can show
// the grant before installing without parsing three manifest formats.
type Summary struct {
	Settings []extension.ConfigDecl // what a person must supply
	Hosts    []string               // where a declared credential would ride
	Tools    []string               // what it would expose to the model, as the model will see them
	Uses     []string               // the base tools a plugin may call: its cage
	Scopes   []string               // what a sign-in would ask for
	URL      string                 // the server it would dial

	// What the shop's product page says in words.
	Described []Tool                     // the plugin's tools with what each does, in its own words
	Secrets   []extension.CredentialDecl // the secrets the host would hold for it (a key, a token)
	Reach     []string                   // the hosts a plugin's code reaches (plugin.json hosts)
	Profile   []string                   // the household's fields a plugin's code reads
	Version   string                     // the plugin's own version
}

// Tool is one tool as the model will see it, with its description.
type Tool struct {
	Name        string
	Description string
}

// Summarize reads the entry's declarations with the same readers an install uses, so what a client
// renders a form from is a declaration that passed validation. A declaration that does not parse adds
// nothing rather than dropping the entry: parse already refused those, so reaching here with one is a
// bug, and a listing that silently omitted an offered entry would be worse than an empty summary.
func (it Item) Summarize() Summary {
	var s Summary
	if it.Manifest != "" {
		if d, err := extension.ParseDecl([]byte(it.Manifest)); err == nil {
			s.Settings = append(s.Settings, d.Config...)
			for _, c := range d.Credentials {
				if c.Host != "" {
					s.Hosts = append(s.Hosts, c.Host)
				}
			}
			s.Secrets = append(s.Secrets, d.Credentials...)
		}
	}
	if it.Carries(extension.PayloadPlugin) {
		var m plugin.Manifest
		if json.Unmarshal([]byte(it.PluginManifest), &m) == nil {
			for _, t := range m.Tools {
				// As the model will see them: a bare "search" says nothing about which search, and the
				// namespaced name is also what an error message will name.
				s.Tools = append(s.Tools, m.Name+"_"+t.Name)
				s.Described = append(s.Described, Tool{Name: m.Name + "_" + t.Name, Description: t.Description})
			}
			s.Secrets = append(s.Secrets, m.Credentials...)
			s.Reach = append(s.Reach, m.Hosts...)
			s.Profile = append(s.Profile, m.Profile...)
			s.Version = m.Version
			s.Uses = append(s.Uses, m.Uses...)
			for _, c := range m.Credentials {
				s.Hosts = append(s.Hosts, c.Host)
			}
			// The client id and secret stay out: what a person needs before agreeing is which access
			// is about to be requested in their name.
			for _, o := range m.OAuth {
				s.Scopes = append(s.Scopes, o.Scopes...)
			}
		}
	}
	if it.Carries(extension.PayloadMCP) {
		if srv, err := mcp.Parse([]byte(it.MCP), it.ID); err == nil {
			s.URL = srv.URL
			if srv.OAuth != nil {
				s.Scopes = append(s.Scopes, srv.OAuth.Scopes...)
			}
		}
	}
	return s
}
