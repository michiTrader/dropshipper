package saasauth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// TestMotorReader is a trusted, read-only adapter for a synthetic worker.
// The worker ID is never accepted from a browser or forwarded to it.
type TestMotorReader func(context.Context) (store.TestMotorOverview, error)

// ConfigureTestMotorReaders must be called before Handler is served. It
// snapshots the provisioner's map. The default is fail-closed; the private pilot may opt in explicitly. No general-purpose reverse proxy is provided.
func (s *Server) ConfigureTestMotorReaders(readers map[string]TestMotorReader) error {
	copyMap := make(map[string]TestMotorReader, len(readers))
	for id, read := range readers {
		if len(id) != 43 || read == nil {
			return errors.New("lector de prueba inválido")
		}
		for _, c := range id {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return errors.New("identificador de prueba inválido")
			}
		}
		copyMap[id] = read
	}
	s.testMotorReaders = copyMap
	return nil
}

func (s *Server) testMotorOverview(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery == "" && s.legacyFor(r.Context(), u.ID, r.PathValue("id")) {
		sendJSON(w, 200, map[string]string{"estado": "motor_real"})
		return
	}
	id, err := s.registry.TestMotorForMember(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "negocio no encontrado")
		return
	}
	if err != nil {
		fail(w, 500, "no se pudo consultar el negocio")
		return
	}
	if r.URL.RawQuery != "" {
		fail(w, 400, "no se admiten parámetros")
		return
	}
	if s.realMotorOverview(w, r, u.ID) {
		return
	}
	if id == "" {
		sendJSON(w, 200, map[string]string{"estado": "sin_asignar"})
		return
	}
	read := s.testMotorReader(id)
	if read == nil {
		fail(w, 503, "instancia de prueba no disponible")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	overview, err := read(ctx)
	if err != nil || ctx.Err() != nil {
		fail(w, 503, "instancia de prueba no disponible")
		return
	}
	sendJSON(w, 200, struct {
		State          string                  `json:"estado"`
		Overview       store.TestMotorOverview `json:"resumen"`
		PanelAvailable bool                    `json:"panel_disponible"`
	}{"prueba", overview, s.testPanelReader(id) != nil})
}

// After membership and reservation resolution, a private-pilot automatic
// reader can dispatch a trusted reservation, without mutable reader maps.
func (s *Server) testMotorReader(id string) TestMotorReader {
	if id == "" {
		return nil
	}
	if s.autoTestOverview != nil {
		return func(ctx context.Context) (store.TestMotorOverview, error) { return s.autoTestOverview(ctx, id) }
	}
	return s.testMotorReaders[id]
}
func (s *Server) testPanelReader(id string) TestPanelReader {
	if id == "" {
		return nil
	}
	if s.autoTestPanel != nil {
		return func(ctx context.Context) (store.TestMotorPanel, error) { return s.autoTestPanel(ctx, id) }
	}
	return s.testPanelReaders[id]
}
