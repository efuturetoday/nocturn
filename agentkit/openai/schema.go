package openai

import "github.com/efuturetoday/nocturn/agentkit"

// renderSchema maps agentkit's canonical Schema to the JSON Schema an OpenAI-compatible endpoint
// accepts: types stay lowercase (a proxy fronting Gemini uppercases them itself).
func renderSchema(s *agentkit.Schema) map[string]any {
	return s.Render(func(t agentkit.SchemaType) string { return string(t) })
}
