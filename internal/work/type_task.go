package work

// TypeTask is a task: something to do; with a time it is a reminder.
const TypeTask = "task"

var taskType = Type{
	Name: TypeTask, Label: "Task", Short: "task", Description: "something to do, with a status; with remind_at it is a reminder", Workflow: true,
	Layout: []Block{{Block: BlockMarkdown}, {Block: BlockPlace}, {Block: BlockImages}, {Block: BlockAttachments}},
}
