package dropkiller

import "testing"

func TestCatalogKeepsFractionalSalesAndProviderMatches(t *testing.T) {
	raw := []byte(`{"data":[{"id":"1","name":"Auto RC 4x4","countryCode":"CO","platformType":"DROPI","soldUnitsLast7Days":68.04,"soldUnitsLast30Days":244.08,"tagNames":["Navidad"]},{"id":"2","name":"Jeep RC","soldUnitsLast7Days":0},{"id":"3","name":"Auto de juguete"}]}`)
	matches, _, err := parseCandidates(raw, searchScope{country: true, platform: true}, "", true)
	if err != nil || len(matches) != 3 {
		t.Fatalf("matches = %+v, error = %v", matches, err)
	}
	first := matches[0]
	if first.Sales7d != 68 || first.Research.Sales30d == nil || *first.Research.Sales30d != 244 || len(first.Tags) != 1 || first.Tags[0] != "Navidad" {
		t.Fatalf("incorrect sales or tags: %+v %+v", first, first.Research)
	}
	if matches[1].Sales7d != 0 || matches[2].Sales7d != -1 {
		t.Fatal("zero sales and missing sales must remain distinct")
	}
	if got := shorterCatalogQuery("carros a control remoto"); got != "carro control" {
		t.Fatalf("broader search = %q", got)
	}
}
