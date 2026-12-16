package api

import (
	"bytes"
	"strings"
	"testing"
)

func TestAssistantMarkdown(t *testing.T) {
	const input = "## Resumen\n\n- **Ventas**\n\n| Producto | Ventas |\n|---|---|\n| Auto | 68 |\n\n<script>alert(1)</script>\n\n[unsafe](javascript:alert%281%29)"
	var html bytes.Buffer
	if err := assistantMarkdown.Convert([]byte(input), &html); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"<h2>", "<ul>", "<strong>", "<table>"} {
		if !strings.Contains(html.String(), kind) {
			t.Errorf("missing %s in %s", kind, html.String())
		}
	}
	if strings.Contains(html.String(), "<script>") || strings.Contains(html.String(), "javascript:") {
		t.Fatalf("unsafe content in %s", html.String())
	}
}
