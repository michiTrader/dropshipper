package dropkiller

import "testing"

func TestBrowseKeepsUnavailableCatalogProducts(t *testing.T) {
	raw := []byte(`{"products":[{"id":"p1","name":"Guirnalda LED","stock":0,"soldUnitsLast7Days":0}]}`)
	scope := searchScope{country: true, platform: true}
	catalog, _, err := parseCandidates(raw, scope, "", true)
	if err != nil || len(catalog) != 1 || catalog[0].Stock != 0 {
		t.Fatalf("catalog = %+v, error = %v", catalog, err)
	}
	winners, _, err := parseCandidates(raw, scope, "", false)
	if err != nil || len(winners) != 0 {
		t.Fatalf("winners = %+v, error = %v", winners, err)
	}
}

func TestBrowseSearchArguments(t *testing.T) {
	schema := map[string]any{"required": []any{"query"}, "properties": map[string]any{
		"query":    map[string]any{"type": "string"},
		"page":     map[string]any{"type": "integer"},
		"in_stock": map[string]any{"type": "boolean"},
	}}
	args, scope, err := searchArgs(schema, "", catalogFilters{}, false, false, 1, true)
	if err != nil || !scope.paginated || args["page"] != 2 || args["query"] != "" {
		t.Fatalf("args = %v, scope = %+v, error = %v", args, scope, err)
	}
	if _, filtered := args["in_stock"]; filtered {
		t.Fatal("catalog should include products without stock")
	}
}
