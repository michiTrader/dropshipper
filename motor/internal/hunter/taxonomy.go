package hunter

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// DiscoveryFilter is an optional local refinement of an actual catalog result.
// Neither a calendar window nor a textual match indicates market demand.
type DiscoveryFilter struct {
	Niche  string `json:"nicho,omitempty"`
	Season string `json:"temporada,omitempty"`
}

type DiscoveryOption struct {
	ID     string `json:"id"`
	Label  string `json:"nombre"`
	Months []int  `json:"meses,omitempty"`
	Active bool   `json:"en_ventana,omitempty"`
}

type rule struct {
	id, label string
	months    []int
	terms     []string
}

var niches = []rule{
	{"hogar", "Hogar y organización", nil, []string{"organizador", "organización", "estante", "almacenamiento", "caja organizadora", "lámpara", "perchero", "cojín", "cortina", "repisa", "decoración", "cesta"}},
	{"cocina", "Cocina y mesa", nil, []string{"cocina", "utensilios", "vaso", "taza", "termo", "recipiente", "vajilla", "mantel", "delantal", "portacomidas", "fiambrera"}},
	{"estudio", "Estudio y oficina", nil, []string{"agenda", "cuaderno", "escritorio", "papelería", "estuche", "cartuchera", "bolígrafo", "marcadores", "archivador", "calendario", "mochila", "portalápices", "planificador"}},
	{"tecnologia", "Accesorios tecnológicos", nil, []string{"cable usb", "soporte celular", "soporte para celular", "funda celular", "funda para celular", "teclado", "mouse", "ratón", "auriculares", "audífonos", "adaptador usb", "soporte portátil", "soporte laptop", "alfombrilla"}},
	{"mascotas", "Mascotas", nil, []string{"mascota", "mascotas", "perro", "gato", "perros", "gatos", "comedero", "rascador", "transportín", "bebedero"}},
	{"ocio", "Juegos y pasatiempos", nil, []string{"rompecabezas", "juego de mesa", "juegos de mesa", "manualidades", "plastilina", "origami", "pintura", "acuarela", "juguete", "juguetes", "peluche", "cometa", "carro control remoto", "carro control"}},
	{"viaje", "Viaje y actividades al aire libre", nil, []string{"mochila", "maleta", "equipaje", "bolso de viaje", "organizador de viaje", "picnic", "sombrilla", "botella reutilizable", "riñonera", "sombrero"}},
	{"regalos", "Regalos y decoración", nil, []string{"regalo", "regalos", "tarjeta", "peluche", "decoración", "adorno", "luces decorativas", "marco de fotos", "portarretrato", "caja de regalo"}},
}

var seasons = []rule{
	{"inicio-ano", "Inicio de año", []int{12, 1, 2}, []string{"agenda", "calendario", "planificador", "organizador", "cuaderno", "papelería", "diario", "inicio de año", "año nuevo"}},
	{"escolar", "Regreso a clases", []int{1, 2, 7, 8}, []string{"escolar", "regreso a clases", "cartuchera", "cuaderno", "mochila", "lonchera", "portalápices", "papelería", "estudio"}},
	{"san-valentin", "San Valentín", []int{1, 2}, []string{"san valentín", "valentine", "corazón", "tarjeta de amor", "regalo para pareja", "peluche", "ramo artificial"}},
	{"madres", "Día de la Madre", []int{4, 5}, []string{"día de la madre", "día de las madres", "regalo para mamá", "portarretrato", "marco de fotos", "tarjeta para mamá", "flores artificiales"}},
	{"amor-amistad", "Amor y Amistad (Colombia)", []int{8, 9}, []string{"amor y amistad", "amigo secreto", "tarjeta", "peluche", "corazón", "regalo para pareja", "regalo de amistad"}},
	{"halloween", "Halloween", []int{9, 10}, []string{"halloween", "calabaza", "disfraz", "telaraña decorativa", "fantasma decorativo", "guirnalda halloween"}},
	{"navidad", "Navidad", []int{11, 12}, []string{"navidad", "navideño", "navideña", "navideños", "navideñas", "christmas", "pesebre", "árbol de navidad", "esferas navideñas", "adviento", "papá noel"}},
}

func (f DiscoveryFilter) Active() bool { return f.Niche != "" || f.Season != "" }

func findRule(options []rule, id string) *rule {
	for i := range options {
		if options[i].id == id {
			return &options[i]
		}
	}
	return nil
}

func (f DiscoveryFilter) Validate() error {
	if f.Niche != "" && findRule(niches, f.Niche) == nil {
		return fmt.Errorf("nicho no reconocido")
	}
	if f.Season != "" && findRule(seasons, f.Season) == nil {
		return fmt.Errorf("temporada no reconocida")
	}
	return nil
}

// DiscoveryOptions describes a planning calendar for Colombia, not measured trends.
func DiscoveryOptions(now time.Time) (niche, season []DiscoveryOption) {
	month := int(now.In(time.FixedZone("Colombia", -5*60*60)).Month())
	for _, item := range niches {
		niche = append(niche, DiscoveryOption{ID: item.id, Label: item.label})
	}
	for _, item := range seasons {
		o := DiscoveryOption{ID: item.id, Label: item.label, Months: append([]int(nil), item.months...)}
		for _, m := range item.months {
			o.Active = o.Active || m == month
		}
		season = append(season, o)
	}
	return
}

type DiscoveryEvidence struct {
	Kind  string `json:"tipo"`
	Label string `json:"nombre"`
	Term  string `json:"termino"`
}

func normalizeDiscovery(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		switch r {
		case 'á', 'à', 'ä', 'â':
			return 'a'
		case 'é', 'è', 'ë', 'ê':
			return 'e'
		case 'í', 'ì', 'ï', 'î':
			return 'i'
		case 'ó', 'ò', 'ö', 'ô':
			return 'o'
		case 'ú', 'ù', 'ü', 'û':
			return 'u'
		case 'ñ':
			return 'n'
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return ' '
	}, s)
	return " " + strings.Join(strings.Fields(s), " ") + " "
}

func hasTerm(normalized, term string) bool {
	return strings.Contains(normalized, normalizeDiscovery(term))
}

// DiscoveryMatch requires explicit text evidence for every selected filter.
// Product title and provider tags are intentionally preferred to unrelated ad copy.
func DiscoveryMatch(f DiscoveryFilter, name string, tags []string) ([]DiscoveryEvidence, bool) {
	if !f.Active() {
		return nil, true
	}
	if f.Validate() != nil {
		return nil, false
	}
	fields := []string{normalizeDiscovery(name)}
	for _, tag := range tags {
		fields = append(fields, normalizeDiscovery(tag))
	}
	contains := func(term string) bool {
		for _, field := range fields {
			if hasTerm(field, term) {
				return true
			}
		}
		return false
	}
	// These refinements are for ordinary products, and intentionally do not classify
	// restricted items as suggested matches even when their generic tags overlap.
	for _, term := range []string{"vape", "vaper", "cigarrillo", "cigarrillos", "tabaco", "nicotina", "whisky", "vodka", "cerveza", "licor", "vino", "ron", "arma", "armas", "munición", "pistola", "cuchillo táctico", "navaja automática", "suplemento", "suplementos", "adelgazante", "quemagrasas", "laxante", "esteroide", "cannabis", "marihuana", "shilajit", "cbd", "thc", "juguete sexual"} {
		if contains(term) {
			return nil, false
		}
	}
	var evidence []DiscoveryEvidence
	for _, selection := range []struct {
		kind, id string
		rules    []rule
	}{
		{"nicho", f.Niche, niches}, {"temporada", f.Season, seasons},
	} {
		if selection.id == "" {
			continue
		}
		r := findRule(selection.rules, selection.id)
		found := ""
		for _, term := range r.terms {
			if contains(term) {
				found = term
				break
			}
		}
		if found == "" {
			return nil, false
		}
		evidence = append(evidence, DiscoveryEvidence{Kind: selection.kind, Label: r.label, Term: found})
	}
	return evidence, true
}
