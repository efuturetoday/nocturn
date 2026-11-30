package work_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/efuturetoday/nocturn/internal/permtree"
	"github.com/efuturetoday/nocturn/internal/work"
)

func recipeType(t *testing.T) work.Type {
	t.Helper()
	ty, ok := work.Builtins().Type(work.TypeRecipe)
	if !ok {
		t.Fatal("no recipe type")
	}
	return ty
}

const pancakes = `{"yield":"4 portions","totalTime":"30 min","ingredients":[{"text":"200 g flour","done":true},{"text":"2 eggs"},{"text":"300 ml milk","done":true}],"steps":["Whisk","Fry"]}`

func TestValidate_NamesWhatToFix(t *testing.T) {
	ty := recipeType(t)
	if err := work.Validate(ty, json.RawMessage(pancakes)); err != nil {
		t.Fatalf("a good recipe: %v", err)
	}
	cases := map[string]string{
		`{"steps":["a"]}`:                                        "data/ingredients: missing",
		`{"ingredients":[{"text":3}],"steps":[]}`:                "data/ingredients/0/text: want a string",
		`{"ingredients":"flour","steps":[]}`:                     "data/ingredients: want a list",
		`{"ingredients":[],"steps":[],"calories":900}`:           "data/calories: not a field here",
		`{"ingredients":[{"text":"x","done":"yes"}],"steps":[]}`: "data/ingredients/0/done: want true or false",
		`[1,2]`: "data: want an object",
	}
	for in, want := range cases {
		err := work.Validate(ty, json.RawMessage(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Validate(%s) = %v, want %q", in, err, want)
		}
	}
	note, _ := work.Builtins().Type(work.TypeNote)
	if err := work.Validate(note, json.RawMessage(`{"x":1}`)); err == nil {
		t.Error("a note took data")
	}
}

func TestLookup(t *testing.T) {
	raw := json.RawMessage(pancakes)
	if v, ok := work.Lookup(raw, "/ingredients/1/text"); !ok || v != "2 eggs" {
		t.Fatalf("Lookup = %v, %v", v, ok)
	}
	if _, ok := work.Lookup(raw, "/ingredients/9"); ok {
		t.Fatal("found an entry past the end")
	}
}

func TestEveryBuiltinLayoutIsMadeOfKnownBlocks(t *testing.T) {
	for _, ty := range work.Builtins().List() {
		if err := work.CheckLayout(ty); err != nil {
			t.Error(err)
		}
	}
}

func TestBlockKinds_EachNameOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range work.BlockKinds() {
		if k.Name() == "" || seen[k.Name()] {
			t.Errorf("block kind %q: empty or registered twice", k.Name())
		}
		seen[k.Name()] = true
		if got, ok := work.BlockKindOf(k.Name()); !ok || got.Name() != k.Name() {
			t.Errorf("BlockKindOf(%q) = %v, %v", k.Name(), got, ok)
		}
	}
	if _, ok := work.BlockKindOf("timeline"); ok {
		t.Error("a kind nobody registered was found")
	}
}

func TestCheckLayout_RefusesABlockNobodyRegistered(t *testing.T) {
	ty := work.Type{Name: "parcel", Layout: []work.Block{{Block: "markdown"}, {Block: "timeline", Path: "/events"}}}
	err := work.CheckLayout(ty)
	if err == nil || !strings.Contains(err.Error(), `layout/1: no block is called "timeline"`) {
		t.Fatalf("CheckLayout = %v", err)
	}
	if err := work.CheckLayout(work.Type{Name: "empty"}); err == nil {
		t.Fatal("a type without a layout passed")
	}
}

func TestFieldLabel_FromTheBlocksThatShowTheField(t *testing.T) {
	ty := recipeType(t)
	for key, want := range map[string]string{
		"data/ingredients": "Ingredients", "data/totalTime": "Time", "data/url": "Source", "body": "Notes",
		"data/description": "Description", "place": "Place", "title": "Title",
	} {
		if got := ty.FieldLabel(key); got != want {
			t.Errorf("FieldLabel(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestStore_RefusesDataThatDoesNotFitItsType(t *testing.T) {
	s := work.New(work.Builtins())
	if _, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Data: json.RawMessage(`{"steps":[]}`)}); err == nil {
		t.Fatal("a recipe without ingredients was kept")
	}
	if _, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Status: work.StatusOpen, Data: json.RawMessage(pancakes)}); err == nil {
		t.Fatal("a recipe was given a status")
	}
	if _, err := s.Create(work.Item{Title: "x", Type: "poem"}); err == nil {
		t.Fatal("an unknown type was kept")
	}
	if _, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Collection: "c-none", Data: json.RawMessage(pancakes)}); err == nil {
		t.Fatal("an item went into a collection there is not")
	}
}

func TestCollections(t *testing.T) {
	s := work.New(work.Builtins())
	recipes, err := s.CreateCollection(work.Collection{Name: "Recipes", Type: work.TypeRecipe})
	if err != nil {
		t.Fatal(err)
	}
	if recipes.View != work.ViewCards {
		t.Fatalf("a recipe collection shows as %q, want cards", recipes.View)
	}
	if _, err := s.CreateCollection(work.Collection{Name: "recipes"}); err == nil {
		t.Fatal("a second collection of the same name")
	}
	if _, err := s.CreateCollection(work.Collection{Name: "Drafts", Type: work.TypeDraft}); err == nil {
		t.Fatal("a collection of drafts")
	}
	it, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Collection: recipes.ID, Data: json.RawMessage(pancakes)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCollection(recipes.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(it.ID); got.Collection != "" {
		t.Fatal("an item kept the id of a deleted collection")
	}
}

func TestAddTo_PutsTheTickedIngredientsOnTheShoppingList(t *testing.T) {
	s := work.New(work.Builtins())
	it, err := s.Create(work.Item{Title: "Pancakes", Type: work.TypeRecipe, Data: json.RawMessage(pancakes)})
	if err != nil {
		t.Fatal(err)
	}
	ty := recipeType(t)
	block := -1
	for i, b := range ty.Layout {
		if b.Block == work.BlockChecklist {
			block = i
		}
	}
	made, err := s.AddTo(it.ID, block, work.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 2 || made[0].Title != "200 g flour" || made[1].Title != "300 ml milk" {
		t.Fatalf("made = %+v", made)
	}
	list, ok := s.CollectionNamed("Shopping list")
	if !ok || list.View != work.ViewList {
		t.Fatalf("shopping list = %+v, %v", list, ok)
	}
	for _, m := range made {
		if m.Collection != list.ID || m.Status != work.StatusOpen || m.Type != work.TypeTask {
			t.Fatalf("made item = %+v", m)
		}
	}
	got, _ := s.Get(it.ID)
	if v, _ := work.Lookup(got.Data, "/ingredients/0/done"); v != false {
		t.Fatalf("the ticked entry stayed ticked: %s", got.Data)
	}
	if again, _ := s.AddTo(it.ID, block, work.Owner); len(again) != 0 {
		t.Fatal("a second press added the same things again")
	}
	if _, err := s.AddTo(it.ID, 0, work.Owner); err == nil {
		t.Fatal("an action on a block that is no checklist")
	}
}

func TestTools_ARecipeIntoACollection(t *testing.T) {
	s := work.New(work.Builtins())
	ts := tools(t, s, env())
	ctx := as(permtree.InChat("c1"))
	if _, err := ts[work.ToolCreate].Call(ctx, `{"title":"Pancakes","collection":"Recipes","data":`+pancakes+`}`); err == nil ||
		!strings.Contains(err.Error(), "collection_create") {
		t.Fatalf("an unknown collection: %v", err)
	}
	if _, err := ts[work.ToolCollectionCreate].Call(ctx, `{"name":"Recipes","type":"recipe"}`); err != nil {
		t.Fatal(err)
	}
	res, err := call(t, ts[work.ToolCreate], ctx, `{"title":"Pancakes","collection":"Recipes","data":`+pancakes+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if res["type"] != "recipe" || res["collection"] != "Recipes" {
		t.Fatalf("made = %v (the collection's type should be the default)", res)
	}
	if _, err := ts[work.ToolCreate].Call(ctx, `{"title":"Bad","type":"recipe","data":{"steps":[]}}`); err == nil ||
		!strings.Contains(err.Error(), "data/ingredients") {
		t.Fatalf("bad data: %v", err)
	}
	out, err := ts[work.ToolList].Call(ctx, `{"types":true}`)
	if err != nil || !strings.Contains(out, "ingredients") || strings.Contains(out, `"draft"`) {
		t.Fatalf("types = %s, %v", out, err)
	}
	out, err = ts[work.ToolCollectionList].Call(ctx, `{}`)
	if err != nil || !strings.Contains(out, `"items":1`) {
		t.Fatalf("collections = %s, %v", out, err)
	}
	res, err = call(t, ts[work.ToolUpdate], ctx, `{"id":"`+res["id"].(string)+`","data":{"ingredients":[{"text":"oat milk"}],"steps":["Fry"]}}`)
	if err != nil || !strings.Contains(string(mustJSON(res["data"])), "oat milk") {
		t.Fatalf("update data = %v, %v", res, err)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
