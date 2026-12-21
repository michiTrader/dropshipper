package api

import (
	"crypto/subtle"
	"net"
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
)

// Only the private SaaS service may request a session for the existing
// single-owner Motor. This endpoint does not accept browser cookies,
// administrator tokens, requested destinations, or workspace identifiers.
func (s *Server) privatePilotLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.TeamAccess || s.CloudPanelOrigin == "" || pilotbridge.ValidateKey(s.PrivatePilotBridgeKey) != nil {
		http.NotFound(w, r)
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() || !s.cloudPanelRequest(w, r) {
		if err != nil || ip == nil || !ip.IsLoopback() {
			http.NotFound(w, r)
		}
		return
	}
	// Reject proxy evidence other than the explicitly constructed HTTPS marker.
	for _, name := range proxyHeaders {
		if name != "X-Forwarded-Proto" && r.Header.Get(name) != "" {
			http.NotFound(w, r)
			return
		}
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 || r.Header.Get("Origin") != s.CloudPanelOrigin ||
		r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get(pilotbridge.KeyHeader)), []byte(s.PrivatePilotBridgeKey)) != 1 {
		http.NotFound(w, r)
		return
	}
	token := s.Settings.AdminToken()
	if !strongCloudToken(token) {
		writeJSON(w, 503, map[string]string{"error": "acceso de nube no configurado"})
		return
	}
	setPanelSession(w, r, token)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
