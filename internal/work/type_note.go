package work

// TypeNote is a note: something kept.
const TypeNote = "note"

var noteType = Type{
	Name: TypeNote, Label: "Note", Short: "note", Description: "something kept: a thought, an idea, a fact",
	Layout: []Block{{Block: BlockImages}, {Block: BlockMarkdown}, {Block: BlockPlace}, {Block: BlockAttachments}},
}
