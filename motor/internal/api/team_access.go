package api

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
)

const accountCookie = "__Host-ds_saas_session"

// Only root-provisioned, loopback diagnostics may use the bridge secret.
// Public requests never use the old administrator token or panel cookie
// in team mode. All ordinary requests consult the live membership registry.
func (s *Server) teamProbe(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() || r.Method != "GET" || r.URL.RawQuery != "" ||
		(r.URL.Path != "/api/estado" && r.URL.Path != "/api/contactos") || pilotbridge.ValidateKey(s.PrivatePilotBridgeKey) != nil {
		return false
	}
	for _, h := range proxyHeaders {
		if h != "X-Forwarded-Proto" && r.Header.Get(h) != "" {
			return false
		}
	}
	return r.Header.Get("Origin") == s.CloudPanelOrigin && r.Header.Get("Cookie") == "" && r.Header.Get("Authorization") == "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(pilotbridge.KeyHeader)), []byte(s.PrivatePilotBridgeKey)) == 1
}
func (s *Server) accountAccess(ctx context.Context, secret string) int {
	if len(secret) != 43 {
		return 401
	}
	if s.teamAuthorizer != nil {
		return s.teamAuthorizer(ctx, secret)
	}
	if pilotbridge.ValidateKey(s.PrivatePilotBridgeKey) != nil {
		return 503
	}
	origin, err := url.Parse(s.CloudPanelOrigin)
	if err != nil {
		return 503
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:18081/auth/internal/legacy-access", nil)
	if err != nil {
		return 503
	}
	req.Host = origin.Host
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set(pilotbridge.KeyHeader, s.PrivatePilotBridgeKey)
	req.AddCookie(&http.Cookie{Name: accountCookie, Value: secret})
	res, err := teamHTTPClient.Do(req)
	if err != nil {
		return 503
	}
	defer res.Body.Close()
	if res.StatusCode == 204 || res.StatusCode == 401 || res.StatusCode == 403 {
		return res.StatusCode
	}
	return 503
}

var teamHTTPClient = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Server) accountRequestStatus(r *http.Request) int {
	c, err := r.Cookie(accountCookie)
	if err != nil {
		return 401
	}
	return s.accountAccess(r.Context(), c.Value)
}
func (s *Server) requireTeamAccess(w http.ResponseWriter, r *http.Request) bool {
	if !s.cloudPanelRequest(w, r) {
		return false
	}
	if !samePanelOrigin(r) {
		writeJSON(w, 403, map[string]string{"error": "origen de solicitud inválido"})
		return false
	}
	status := s.accountRequestStatus(r)
	if status == 204 {
		return true
	}
	if status == 503 {
		writeJSON(w, 503, map[string]any{"error": "El acceso a tu cuenta no está disponible. Reintenta.", "enlace_saas_privado": true, "acceso_equipo": true})
		return false
	}
	// A removed member is treated as signed out of the operational panel.
	writeJSON(w, 401, map[string]any{"error": "Entra con Google y selecciona un negocio autorizado.", "enlace_saas_privado": true, "acceso_equipo": true})
	return false
}
