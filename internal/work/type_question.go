package work

// TypeQuestion is a question: something the owner is asked, which waits on them.
const TypeQuestion = "question"

var questionType = Type{
	Name: TypeQuestion, Label: "Question", Short: "ask", Description: "something the owner is asked; it waits on them", Workflow: true, Waits: true,
	Layout: []Block{{Block: BlockMarkdown}, {Block: BlockImages}, {Block: BlockAttachments}},
}
