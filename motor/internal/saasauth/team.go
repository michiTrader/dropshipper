package saasauth

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func (s *Server) EnablePrivateTeams() error {
	if s.pilot == nil || s.provider == nil || s.pilot.googleEmail == "" {
		return errors.New("el equipo privado requiere Google configurado")
	}
	s.privateTeams = true
	return nil
}
func (s *Server) googleTeamUser(w http.ResponseWriter, r *http.Request) (tenancy.User, bool) {
	if !s.privateTeams {
		fail(w, 404, "equipo no habilitado")
		return tenancy.User{}, false
	}
	u, ok := s.user(w, r)
	if !ok {
		return u, false
	}
	cookie, _ := r.Cookie(sessionCookie)
	allowed, err := s.registry.GoogleSession(r.Context(), cookie.Value, u.ID)
	if err != nil {
		fail(w, 500, "no se pudo comprobar la sesión")
		return u, false
	}
	if !allowed {
		fail(w, 403, "Vuelve a entrar con Google para gestionar accesos.")
		return u, false
	}
	return u, true
}
func teamError(w http.ResponseWriter, err error) {
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "Acceso o invitación no encontrada.")
		return
	}
	if errors.Is(err, tenancy.ErrTeamConflict) {
		fail(w, 409, "No se pudo completar: verifica los datos y permisos.")
		return
	}
	fail(w, 500, "No se pudo completar la operación.")
}
func teamInput(w http.ResponseWriter, r *http.Request, in any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(in) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "Datos inválidos.")
		return false
	}
	return true
}
func (s *Server) pendingInvites(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	list, err := s.registry.PendingInvites(r.Context(), u.ID)
	if err != nil {
		teamError(w, err)
		return
	}
	sendJSON(w, 200, list)
}
func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	if err := s.registry.AcceptInvite(r.Context(), u.ID, r.PathValue("invite")); err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) workspaceTeam(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	team, err := s.registry.WorkspaceTeam(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		teamError(w, err)
		return
	}
	sendJSON(w, 200, team)
}
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Email string `json:"correo"`
	}
	if !teamInput(w, r, &in) {
		return
	}
	invite, err := s.registry.Invite(r.Context(), u.ID, r.PathValue("id"), in.Email)
	if err != nil {
		teamError(w, err)
		return
	}
	sendJSON(w, 201, invite)
}
func (s *Server) cancelInvite(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	if err := s.registry.CancelInvite(r.Context(), u.ID, r.PathValue("id"), r.PathValue("invite")); err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	if err := s.registry.RemoveMember(r.Context(), u.ID, r.PathValue("id"), r.PathValue("member")); err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) transferWorkspace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Target  string `json:"destino"`
		Confirm string `json:"confirmacion"`
		Keep    bool   `json:"conservar_acceso"`
	}
	if !teamInput(w, r, &in) {
		return
	}
	if err := s.registry.TransferWorkspace(r.Context(), u.ID, r.PathValue("id"), in.Target, in.Confirm, in.Keep); err != nil {
		teamError(w, err)
		return
	}
	clearLegacyCookie(w)
	w.WriteHeader(204)
}
func (s *Server) renameWorkspace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"nombre"`
	}
	if !teamInput(w, r, &in) {
		return
	}
	if err := s.registry.RenameWorkspace(r.Context(), u.ID, r.PathValue("id"), in.Name); err != nil {
		teamError(w, err)
		return
	}
	w.WriteHeader(204)
}

// Only the fixed, local Motor can introspect the account cookie using its
// root-provisioned shared key. Do not accept a workspace ID from a browser.
func (s *Server) legacyAccess(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if !s.privateTeams || s.legacy == nil || err != nil || ip == nil || !ip.IsLoopback() || r.URL.RawQuery != "" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get(pilotbridge.KeyHeader)), []byte(s.legacy.key)) != 1 {
		http.NotFound(w, r)
		return
	}
	u, ok := s.googleTeamUser(w, r)
	if !ok {
		return
	}
	if !s.legacyFor(r.Context(), u.ID, s.legacy.workspace) {
		fail(w, 403, "No tienes acceso a este negocio.")
		return
	}
	w.WriteHeader(204)
}
