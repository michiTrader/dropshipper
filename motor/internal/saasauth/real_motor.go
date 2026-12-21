package saasauth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// RealMotorReader is a trusted read-only worker adapter, never a browser URL.
type RealMotorReader func(context.Context) (realworker.Snapshot, error)

// ConfigureRealMotorReaders is startup-only. An unconfigured reservation never
// starts a runtime or falls back to another business's real data.
func (s *Server) ConfigureRealMotorReaders(readers map[string]RealMotorReader) error {
	copyMap := make(map[string]RealMotorReader, len(readers))
	for id, read := range readers {
		if len(id) != 43 || !realworker.ValidID(id) || read == nil {
			return errors.New("lector real inválido")
		}
		copyMap[id] = read
	}
	s.realMotorReaders = copyMap
	return nil
}

func (s *Server) realMotorOverview(w http.ResponseWriter, r *http.Request, userID string) bool {
	id, err := s.registry.RealMotorForOwner(r.Context(), userID, r.PathValue("id"))
	if errors.Is(err, tenancy.ErrNotFound) {
		return false
	}
	if err != nil {
		fail(w, 500, "no se pudo consultar el Motor")
		return true
	}
	if id == "" {
		return false
	}
	read := s.realMotorReaders[id]
	if read == nil {
		sendJSON(w, 200, map[string]string{"estado": "motor_aislado_reservado"})
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	snap, err := read(ctx)
	st := snap.Stats
	if err != nil || ctx.Err() != nil || snap.Worker != id || st.ChatsToday < 0 || st.PendingApproval < 0 || st.Drafts < 0 || st.OrdersMonth < 0 {
		sendJSON(w, 200, map[string]string{"estado": "motor_aislado_no_disponible"})
		return true
	}
	sendJSON(w, 200, map[string]any{"estado": "motor_aislado", "resumen": map[string]int{
		"chats_hoy": st.ChatsToday, "por_aprobar": st.PendingApproval, "borradores": st.Drafts, "pedidos_mes": st.OrdersMonth,
	}})
	return true
}
