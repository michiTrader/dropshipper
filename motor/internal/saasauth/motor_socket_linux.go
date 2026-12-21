//go:build linux

package saasauth

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// ConfigureTestMotorSockets wires only explicitly provisioned local synthetic
// workers. Call before serving HTTP. No browser may supply a socket address,
// and no production command calls this method. The local transport checks
// permissions and worker identity on every read.
func (s *Server) ConfigureTestMotorSockets(sockets map[string]string) error {
	readers := make(map[string]TestMotorReader, len(sockets))
	seen := make(map[string]bool, len(sockets))
	for id, socket := range sockets {
		if !filepath.IsAbs(socket) || filepath.Clean(socket) != socket || filepath.Base(socket) != "worker.sock" || seen[socket] {
			return errors.New("ruta de instancia de prueba inválida o repetida")
		}
		seen[socket] = true
		readers[id] = func(ctx context.Context) (store.TestMotorOverview, error) {
			return motorpreview.Read(ctx, socket, id)
		}
	}
	return s.ConfigureTestMotorReaders(readers)
}

// ConfigureTestMotorSupervisor accepts only an explicit set of reservations
// from the trusted test harness. Membership checks still precede every access.
// The caller owns supervisor shutdown; the private pilot may opt in explicitly.
func (s *Server) ConfigureTestMotorSupervisor(supervisor *motorpreview.Supervisor, ids []string) error {
	if supervisor == nil || len(ids) > 8 {
		return errors.New("supervisor de prueba inválido")
	}
	readers := make(map[string]TestMotorReader, len(ids))
	panels := make(map[string]TestPanelReader, len(ids))
	for _, id := range ids {
		if _, exists := readers[id]; exists {
			return errors.New("instancia de prueba repetida")
		}
		readers[id] = func(ctx context.Context) (store.TestMotorOverview, error) { return supervisor.Read(ctx, id) }
		panels[id] = func(ctx context.Context) (store.TestMotorPanel, error) { return supervisor.ReadPanel(ctx, id) }
	}
	if err := s.ConfigureTestMotorReaders(readers); err != nil {
		return err
	}
	return s.ConfigureTestPanelReaders(panels)
}
