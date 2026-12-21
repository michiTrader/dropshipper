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
// snapshots the provisioner's map. The production command does not call it;
// the default is fail-closed. No general-purpose reverse proxy is provided.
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
	if id == "" {
		sendJSON(w, 200, map[string]string{"estado": "sin_asignar"})
		return
	}
	read := s.testMotorReaders[id]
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
	}{"prueba", overview, s.testPanelReaders[id] != nil})
}
