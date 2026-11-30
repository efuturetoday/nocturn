package work

import "github.com/efuturetoday/nocturn/agentkit"

// TypeRecipe is a recipe: a dish to cook, its ingredients to tick and its steps.
const TypeRecipe = "recipe"

var recipeType = Type{
	Name: TypeRecipe, Label: "Recipe", Short: "dish", Card: true,
	Description: "a dish to cook: yield, time, ingredients to tick, steps, where it came from",
	Schema: agentkit.Object(
		agentkit.Prop("description", agentkit.String("A sentence or two about the dish")),
		agentkit.Prop("yield", agentkit.String(`How much it makes ("4 portions")`)),
		agentkit.Prop("totalTime", agentkit.String(`How long it takes in all ("45 min")`)),
		agentkit.Prop("ingredients", agentkit.Array(agentkit.Object(
			agentkit.Prop("text", agentkit.String(`One ingredient with its amount ("200 g flour")`)),
			agentkit.Prop("done", agentkit.Bool("Ticked")),
		).Require("text"), "The ingredients, one entry each")),
		agentkit.Prop("steps", agentkit.Array(agentkit.String("One step"), "The steps, in order")),
		agentkit.Prop("url", agentkit.String("Where the recipe came from")),
	).Require("ingredients", "steps"),
	Layout: []Block{
		{Block: BlockImages},
		{Block: BlockFacts, Facts: []Fact{{Label: "Time", Path: "/totalTime"}, {Label: "Yield", Path: "/yield"}}},
		{Block: BlockMarkdown, Path: "/description"},
		{Block: BlockChecklist, Path: "/ingredients", Label: "Ingredients",
			Actions: []BlockAction{{Action: ActionAddTo, Collection: "Shopping list", Label: "Add ticked to shopping list"}}},
		{Block: BlockSteps, Path: "/steps", Label: "Steps"},
		{Block: BlockLinks, Path: "/url", Label: "Source"},
		{Block: BlockMarkdown, Label: "Notes"},
		{Block: BlockAttachments},
	},
}
