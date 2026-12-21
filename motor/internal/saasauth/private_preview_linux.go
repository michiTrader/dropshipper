//go:build linux

package saasauth

import (
	"context"
	"errors"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
)

// ConfigurePrivatePilotPreview permits only explicit, owner-controlled
// workspace IDs in the private pilot. This is synthetic read-only data;
// it never imports a catalog or starts the legacy Motor.
func (s *Server) ConfigurePrivatePilotPreview(ctx context.Context, supervisor *motorpreview.Supervisor, workspaces []string) error {
	if s.pilot == nil || supervisor == nil || len(workspaces) == 0 || len(workspaces) > 8 {
		return errors.New("configuración de vista sintética inválida")
	}
	seen := make(map[string]bool, len(workspaces))
	for _, id := range workspaces {
		if seen[id] {
			return errors.New("negocio de prueba repetido")
		}
		seen[id] = true
		w, err := s.registry.Workspace(ctx, s.pilot.owner.ID, id)
		if err != nil || w.Role != "owner" {
			return errors.New("negocio de prueba no pertenece al piloto")
		}
	}
	ids := make([]string, 0, len(workspaces))
	for _, id := range workspaces {
		worker, err := s.registry.ReserveTestMotor(ctx, id)
		if err != nil {
			return errors.New("no se pudo reservar la instancia sintética")
		}
		ids = append(ids, worker)
	}
	return s.ConfigureTestMotorSupervisor(supervisor, ids)
}

// EnablePrivatePilotAutoPreview opts in to automatic synthetic reservations
// on new business creation. Existing unreserved businesses stay unreserved.
// Only the private pilot can use this mode; no external connections are made.
func (s *Server) EnablePrivatePilotAutoPreview(supervisor *motorpreview.Supervisor) error {
	if s.pilot == nil || supervisor == nil {
		return errors.New("modo automático requiere piloto privado")
	}
	s.autoTestOverview = supervisor.Read
	s.autoTestPanel = supervisor.ReadPanel
	return nil
}
