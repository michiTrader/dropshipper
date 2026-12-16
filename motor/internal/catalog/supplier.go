package catalog

import (
	"strings"
	"unicode/utf8"
)

func CleanSupplierDetails(text string) string {
	text = strings.TrimSpace(text)
	const maxBytes = 60_000
	const suffix = "\n[Ficha extensa, texto recortado]"
	if len(text) <= maxBytes {
		return text
	}
	end := maxBytes - len(suffix)
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return strings.TrimSpace(text[:end]) + suffix
}
