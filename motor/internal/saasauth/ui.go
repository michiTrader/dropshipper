package saasauth

import (
	"embed"
	"net/http"
)

//go:embed ui/index.html ui/app.js ui/operations.js ui/whatsapp.js ui/inbox.js ui/assistant.js ui/money.js ui/styles.css
var workspaceUI embed.FS

func workspaceAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := workspaceUI.ReadFile("ui/" + name)
		if err != nil {
			fail(w, http.StatusNotFound, "recurso no encontrado")
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; object-src 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	}
}
