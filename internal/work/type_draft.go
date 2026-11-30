package work

// TypeDraft is a draft: a call an agent parked for the owner, made by the workspace's approver alone.
const TypeDraft = "draft"

var draftType = Type{
	Name: TypeDraft, Label: "Draft", Short: "draft", Description: "a call an agent parked for the owner's review; only the gate makes one",
	Workflow: true, Parked: true,
	Layout: []Block{{Block: BlockCall}, {Block: BlockMarkdown}, {Block: BlockAttachments}},
}
