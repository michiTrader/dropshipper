package hunter

import (
	"testing"
	"time"
)

func TestDiscoveryMatch(t *testing.T) {
	f := DiscoveryFilter{Niche: "hogar", Season: "navidad"}
	tests := []struct {
		name string
		tags []string
		want bool
	}{
		{"LÁMPARA NAVIDEÑA", nil, true},
		{"Lámpara", []string{"decoración de Navidad"}, true},
		{"Lampara solar", nil, false},
		{"Navidad", nil, false},
		{"LAMPARAZO navidad", nil, false},
		{"Lámpara navideña + vape", nil, false},
		{"Lámpara navideña", []string{"suplementos"}, false},
	}
	for _, tc := range tests {
		evidence, got := DiscoveryMatch(f, tc.name, tc.tags)
		if got != tc.want || got && (len(evidence) != 2 || evidence[0].Kind != "nicho" || evidence[1].Kind != "temporada") {
			t.Errorf("%s %v: got %v %v; want %v", tc.name, tc.tags, got, evidence, tc.want)
		}
	}
	if _, ok := DiscoveryMatch(DiscoveryFilter{}, "Desconocido", nil); !ok {
		t.Fatal("inactive filter must retain prior behavior")
	}
	if (DiscoveryFilter{Season: "unknown"}).Validate() == nil {
		t.Fatal("unknown season accepted")
	}
	if _, ok := DiscoveryMatch(DiscoveryFilter{Niche: "unknown"}, "hogar", nil); ok {
		t.Fatal("unknown niche matched")
	}
}

func TestDiscoveryCalendarColombia(t *testing.T) {
	_, options := DiscoveryOptions(time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC))
	active := map[string]bool{}
	for _, option := range options {
		active[option.ID] = option.Active
	}
	if !active["navidad"] || active["inicio-ano"] || active["halloween"] {
		t.Fatalf("expected Colombia November planning window: %+v", active)
	}
	_, options = DiscoveryOptions(time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC))
	for _, option := range options {
		if option.ID == "amor-amistad" && !option.Active {
			t.Fatal("September Colombian planning window missing")
		}
	}
}
