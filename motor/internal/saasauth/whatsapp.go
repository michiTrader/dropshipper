package saasauth

import (
	"errors"
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func whatsappError(w http.ResponseWriter, err error) {
	if errors.Is(err, tenancy.ErrWhatsAppConflict) {
		fail(w, http.StatusConflict, "el número o la conexión no está disponible; verifica su registro")
		return
	}
	operationError(w, err)
}

func (s *Server) listWhatsApp(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset, ok := operationPage(w, r)
	if !ok {
		return
	}
	out, err := s.registry.ListWhatsAppConnections(r.Context(), u.ID, r.PathValue("id"), limit, offset)
	if err != nil {
		whatsappError(w, err)
		return
	}
	views := make([]whatsappView, 0, len(out))
	for _, c := range out {
		v, err := s.whatsappView(r, u.ID, r.PathValue("id"), c)
		if err != nil {
			whatsappError(w, err)
			return
		}
		views = append(views, v)
	}
	sendJSON(w, http.StatusOK, views)
}

func (s *Server) getWhatsApp(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	out, err := s.registry.GetWhatsAppConnection(r.Context(), u.ID, r.PathValue("id"), r.PathValue("connection"))
	if err != nil {
		whatsappError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, out)
}

func (s *Server) saveWhatsApp(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in tenancy.WhatsAppConnectionInput
	if !readOperation(w, r, &in) {
		return
	}
	out, err := s.registry.SaveWhatsAppConnection(r.Context(), u.ID, r.PathValue("id"), r.PathValue("connection"), in)
	if err != nil {
		whatsappError(w, err)
		return
	}
	code := http.StatusOK
	if r.Method == http.MethodPost {
		code = http.StatusCreated
	}
	sendJSON(w, code, out)
}

func (s *Server) disableWhatsApp(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if err := s.registry.DisableWhatsAppConnection(r.Context(), u.ID, r.PathValue("id"), r.PathValue("connection")); err != nil {
		whatsappError(w, err)
		return
	}
	if s.webLink != nil {
		s.webLink.Stop(r.PathValue("id"), r.PathValue("connection"))
	}
	w.WriteHeader(http.StatusNoContent)
}
