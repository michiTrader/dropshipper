package dropi

import (
	"encoding/json"
	"io"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

func supplierDetails(obj map[string]any) string {
	var parts []string
	seen := map[string]bool{}
	add := func(text string) {
		text = supplierText(text)
		if text != "" && !seen[text] {
			parts = append(parts, text)
			seen[text] = true
		}
	}
	for _, field := range []string{"long_description", "description_long", "descripcion_larga", "longDescription", "descriptionLong", "detailed_description", "extended_description", "long_description_html", "description_html", "html_description", "descriptionHtml", "description", "descripcion", "short_description", "descripcion_corta"} {
		switch value := obj[field].(type) {
		case string:
			add(value)
		case map[string]any:
			for _, key := range []string{"long", "html", "text", "value", "content", "short"} {
				if text, ok := value[key].(string); ok {
					add(text)
				}
			}
		}
	}
	for _, field := range []struct{ key, label string }{
		{"specifications", "Especificaciones"}, {"specification", "Especificaciones"}, {"technical_specs", "Ficha técnica"},
		{"especificaciones", "Especificaciones"}, {"dimensions", "Dimensiones"}, {"medidas", "Medidas"}, {"dimensiones", "Dimensiones"},
		{"package_dimensions", "Dimensiones del empaque"}, {"materials", "Materiales"}, {"material", "Material"},
		{"package_contents", "Contenido"}, {"content", "Contenido"}, {"contenido", "Contenido"},
	} {
		switch value := obj[field.key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				add(field.label + ": " + value)
			}
		case map[string]any, []any:
			if raw, err := json.Marshal(value); err == nil && len(raw) > 2 {
				add(field.label + ": " + string(raw))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// supplierText preserves visible text and line breaks from rich descriptions.
func supplierText(source string) string {
	var out strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(source))
	var hidden string
	for {
		kind := tokens.Next()
		switch kind {
		case html.ErrorToken:
			if tokens.Err() != io.EOF {
				return ""
			}
			var lines []string
			for _, line := range strings.Split(out.String(), "\n") {
				line = strings.Join(strings.FieldsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
				if line != "" {
					lines = append(lines, line)
				}
			}
			return strings.Join(lines, "\n")
		case html.TextToken:
			if hidden == "" {
				out.Write(tokens.Text())
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := tokens.TagName()
			tag := string(name)
			if hidden != "" {
				if tag == hidden && kind == html.EndTagToken {
					hidden = ""
				}
				continue
			}
			switch tag {
			case "script", "style", "template":
				if kind == html.StartTagToken {
					hidden = tag
				}
			case "p", "br", "li", "div", "tr", "h1", "h2", "h3", "h4":
				out.WriteByte('\n')
			case "td", "th":
				out.WriteByte(' ')
			}
		}
	}
}
