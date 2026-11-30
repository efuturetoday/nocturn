// Package turnctx carries what identifies the turn a call belongs to through a context.Context: the
// chat it is part of, or the device a spoken session runs on.
//
// It is a leaf on purpose: the chat manager stamps the id, the wake tool, the approval broker and the
// log handler read it, and none of them should have to import the others to do so.
package turnctx

import "context"

type chatIDKey struct{}

// WithChatID stamps the current chat id onto ctx. The chat manager sets it when it creates a
// session, so anything raised during that chat's turn (a wake, an approval, a log line) can name it.
// Nothing is captured but the id string.
func WithChatID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, chatIDKey{}, id)
}

// ChatID returns the chat id carried by ctx, or "" when ctx belongs to no chat (a bare context, an
// agent run without one).
func ChatID(ctx context.Context) string {
	id, _ := ctx.Value(chatIDKey{}).(string)
	return id
}

type deviceKey struct{}

// WithDevice stamps onto ctx the name of the device the work runs on: the satellite a spoken session
// was opened from. The daemon sets it when it starts the session, so an approval the session raises
// can say which room asked — the permission column it is decided in, voice, is the same for all of
// them.
func WithDevice(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, deviceKey{}, name)
}

// Device returns the device name carried by ctx, or "" when the work runs on no device of its own (a
// chat, an agent run).
func Device(ctx context.Context) string {
	name, _ := ctx.Value(deviceKey{}).(string)
	return name
}
