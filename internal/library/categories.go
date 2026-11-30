package library

import "slices"

// Category is a shelf of the Library: the id an entry names (Item.Category) and the words it is
// shown under.
type Category struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Categories are the Library's shelves, in the order it shows them: what an entry does for a
// household, never what it is made of (a skill, a plugin, a server is a filter of the search). A new
// shelf is a line here; every entry of the published catalog names one of them (catalog_test). An
// entry of another catalog that names none, or one this build does not know, stands on no shelf of
// its own and is still found by the search.
var Categories = []Category{
	{ID: "everyday", Label: "Everyday"},
	{ID: "on-the-go", Label: "On the go"},
	{ID: "home", Label: "Home"},
	{ID: "mail-calendar", Label: "Mail & calendar"},
	{ID: "money", Label: "Money"},
	{ID: "work", Label: "Work"},
	{ID: "reading", Label: "Reading & research"},
	{ID: "developer", Label: "Developer"},
}

// KnownCategory reports whether id names one of Categories.
func KnownCategory(id string) bool {
	return slices.ContainsFunc(Categories, func(c Category) bool { return c.ID == id })
}
