package saasauth

import (
	"errors"
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/saasweb"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// ConfigureWebLink is injectable for tests and a future approved provider.
// No live provider is configured by cmd/saas-auth.
func (s *Server) ConfigureWebLink(service *saasweb.Service) error {
	if service == nil || s.webLink != nil {
		return errors.New("configuración de vinculación inválida")
	}
	s.webLink = service
	return nil
}
func (s *Server) webAccess(w http.ResponseWriter, r *http.Request) (string, bool) {
	u, ok := s.user(w, r)
	if !ok {
		return "", false
	}
	workspace, err := s.registry.Workspace(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		operationError(w, err)
		return "", false
	}
	if workspace.Role != "owner" {
		operationError(w, tenancy.ErrCatalogForbidden)
		return "", false
	}
	c, err := s.registry.GetWhatsAppConnection(r.Context(), u.ID, r.PathValue("id"), r.PathValue("connection"))
	if err != nil {
		operationError(w, err)
		return "", false
	}
	if c.Status != "pending" || c.Channel != "web" {
		operationError(w, tenancy.ErrOperationInvalid)
		return "", false
	}
	if s.webLink == nil {
		fail(w, 503, "vinculación QR no habilitada")
		return "", false
	}
	return u.ID, true
}
func webLinkError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, saasweb.ErrBusy):
		fail(w, 409, "vinculación en curso")
	case errors.Is(err, saasweb.ErrUnavailable):
		fail(w, 503, "servicio QR no disponible")
	default:
		operationError(w, err)
	}
}
func (s *Server) startWebLink(w http.ResponseWriter, r *http.Request) {
	user, ok := s.webAccess(w, r)
	if !ok {
		return
	}
	status, err := s.webLink.Start(r.Context(), user, r.PathValue("id"), r.PathValue("connection"))
	if err != nil {
		webLinkError(w, err)
		return
	}
	sendJSON(w, 200, status)
}
func (s *Server) getWebLink(w http.ResponseWriter, r *http.Request) {
	user, ok := s.webAccess(w, r)
	if !ok {
		return
	}
	status, err := s.webLink.Status(r.Context(), user, r.PathValue("id"), r.PathValue("connection"))
	if err != nil {
		webLinkError(w, err)
		return
	}
	sendJSON(w, 200, status)
}
func (s *Server) cancelWebLink(w http.ResponseWriter, r *http.Request) {
	user, ok := s.webAccess(w, r)
	if !ok {
		return
	}
	if err := s.webLink.Cancel(r.Context(), user, r.PathValue("id"), r.PathValue("connection")); err != nil {
		webLinkError(w, err)
		return
	}
	w.WriteHeader(204)
}
