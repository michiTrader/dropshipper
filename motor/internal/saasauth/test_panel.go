package saasauth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	webassets "github.com/michiTrader/dropshipper/motor/internal/api/web"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type TestPanelReader func(context.Context) (store.TestMotorPanel, error)

// Readers are provided only by the trusted test harness or explicit private
// pilot configuration. This panel is read-only and synthetic.
func (s *Server) ConfigureTestPanelReaders(readers map[string]TestPanelReader) error {
	m := make(map[string]TestPanelReader, len(readers))
	for id, read := range readers {
		if read == nil || s.testMotorReaders[id] == nil {
			return errors.New("panel sin instancia de prueba")
		}
		m[id] = read
	}
	s.testPanelReaders = m
	return nil
}

func (s *Server) testPanelAccess(w http.ResponseWriter, r *http.Request) (tenancy.Workspace, TestPanelReader, bool) {
	var empty tenancy.Workspace
	u, ok := s.user(w, r)
	if !ok {
		return empty, nil, false
	}
	workspace, err := s.registry.Workspace(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "negocio no encontrado")
		return empty, nil, false
	}
	if err != nil {
		fail(w, 500, "no se pudo consultar el negocio")
		return empty, nil, false
	}
	id, err := s.registry.TestMotorForMember(r.Context(), u.ID, workspace.ID)
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "negocio no encontrado")
		return empty, nil, false
	}
	if err != nil {
		fail(w, 500, "no se pudo consultar el negocio")
		return empty, nil, false
	}
	if r.URL.RawQuery != "" {
		fail(w, 400, "no se admiten parámetros")
		return empty, nil, false
	}
	reader := s.testPanelReaders[id]
	if id == "" || reader == nil {
		fail(w, 404, "panel de prueba no disponible")
		return empty, nil, false
	}
	return workspace, reader, true
}

func (s *Server) testPanelPage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.testPanelAccess(w, r); !ok {
		return
	}
	workspaceAsset("motor-panel.html", "text/html; charset=utf-8")(w, r)
}

func (s *Server) testPanelData(w http.ResponseWriter, r *http.Request) {
	workspace, reader, ok := s.testPanelAccess(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	panel, err := reader(ctx)
	if err != nil || ctx.Err() != nil {
		fail(w, 503, "instancia de prueba no disponible")
		return
	}
	sendJSON(w, 200, struct {
		Name     string               `json:"negocio"`
		Currency string               `json:"moneda"`
		Panel    store.TestMotorPanel `json:"panel"`
	}{workspace.Name, workspace.Currency, panel})
}

func (s *Server) testPanelAsset(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.testPanelAccess(w, r); !ok {
		return
	}
	asset := r.PathValue("asset")
	if asset == "panel.js" {
		workspaceAsset("motor-panel.js", "application/javascript; charset=utf-8")(w, r)
		return
	}
	if asset == "panel.css" {
		workspaceAsset("motor-panel.css", "text/css; charset=utf-8")(w, r)
		return
	}
	var name, contentType string
	switch asset {
	case "styles.css":
		name, contentType = asset, "text/css; charset=utf-8"
	case "icon.svg":
		name, contentType = asset, "image/svg+xml"
	case "":
		switch r.PathValue("font") {
		case "barlow-latin-400-normal.woff2", "barlow-latin-500-normal.woff2", "barlow-latin-600-normal.woff2", "barlow-latin-700-normal.woff2", "jetbrains-mono-latin-400-normal.woff2", "jetbrains-mono-latin-500-normal.woff2", "jetbrains-mono-latin-700-normal.woff2":
			name, contentType = "fonts/"+r.PathValue("font"), "font/woff2"
		}
	}
	if name == "" {
		fail(w, 404, "recurso no encontrado")
		return
	}
	data, err := webassets.FS.ReadFile(name)
	if err != nil {
		fail(w, 404, "recurso no encontrado")
		return
	}
	if asset == "styles.css" {
		data = []byte(strings.ReplaceAll(string(data), "url(/fonts/", "url(fonts/"))
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(200)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
