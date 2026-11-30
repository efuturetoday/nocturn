package permtree

import "context"

type holderKey struct{}
type extensionKey struct{}

// WithHolder is ctx carrying h as whom the work is for: the column every decision under ctx is read
// from. The surface that started the work sets it (a chat turn, an agent run, a remote call, a spoken
// session), never the model, and a later WithHolder replaces it: a sub-agent's work is its own.
func WithHolder(ctx context.Context, h Holder) context.Context {
	return context.WithValue(ctx, holderKey{}, h)
}

// HolderOf is the holder on ctx. ok is false when none was set, which no decision may read as
// anybody's.
func HolderOf(ctx context.Context) (h Holder, ok bool) {
	h, ok = ctx.Value(holderKey{}).(Holder)
	return h, ok && h != ""
}

// WithExtension is ctx carrying that what runs under it is the extension's own code, doing work for
// the holder already on ctx: a plugin's guest calling the tools its manifest uses. A decision under
// it must pass both columns, the extension's and the holder's.
func WithExtension(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, extensionKey{}, Extension(name))
}

// ExtensionOf is the extension whose own code runs under ctx, if any.
func ExtensionOf(ctx context.Context) (h Holder, ok bool) {
	h, ok = ctx.Value(extensionKey{}).(Holder)
	return h, ok
}
