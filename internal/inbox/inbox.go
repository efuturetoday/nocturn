// Package inbox is what a workspace tells its owner: one list of what needs an answer and what
// happened, newest first, each item with a read state every device shares.
//
// A Box is the inbox. It knows no kind of item: it gathers the items of the sources registered with
// it (an approval waiting, a device asking to join, an agent's finished run, what the Log kept),
// gives each item an id unique in the box ("<source>:<the source's own id>"), puts what waits above
// the rest, and routes a read mark to the source the id names. Each source owns its items, the
// detail only its kind has, and its read state; a source that has none (what waits is answered, not
// read) is never marked. A new kind of item is a new source, registered where the box is composed.
//
// A Log is the inbox's memory, in inbox.json: what would otherwise be gone the moment it was shown
// (an answered approval, a fired reminder, a notice). It stores what a producer hands it, under the
// producer's kind, with the producer's own data, and knows none of them.
//
// It is a record, never an authority: nothing reads it to decide anything.
package inbox
