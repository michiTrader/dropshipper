package saasauth

import (
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func (s *Server) getAssistant(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	out, err := s.registry.GetAssistant(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, out)
}

func (s *Server) saveAssistant(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in tenancy.AssistantInput
	if !readOperation(w, r, &in) {
		return
	}
	out, err := s.registry.SaveAssistant(r.Context(), u.ID, r.PathValue("id"), in)
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, out)
}
