package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func strongCloudToken(token string) bool {
	return len(strings.TrimSpace(token)) >= 32
}

// ValidateCloudPanel rejects unsafe cloud configuration before the listener or
// live integrations start. This is a single-owner pilot, not SaaS tenancy.
func ValidateCloudPanel(publicOrigin, bindHost, token string) error {
	if publicOrigin == "" {
		return nil
	}
	u, err := url.Parse(publicOrigin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		u.String() != publicOrigin || strings.Contains(publicOrigin, "#") {
		return errors.New("CLOUD_PANEL_ORIGIN debe ser un origen HTTPS exacto, sin ruta")
	}
	if ip := net.ParseIP(bindHost); ip == nil || !ip.IsLoopback() {
		return errors.New("el Motor en nube debe escuchar en una IP loopback")
	}
	if !strongCloudToken(token) {
		return errors.New("el acceso en nube requiere un token de administrador de al menos 32 caracteres")
	}
	return nil
}

// The local TLS reverse proxy must preserve Host and overwrite
// X-Forwarded-Proto. Never trust forwarded HTTPS from a non-loopback peer.
func (s *Server) cloudPanelRequest(w http.ResponseWriter, r *http.Request) bool {
	if s.CloudPanelOrigin == "" {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	secure := r.TLS != nil || (err == nil && ip != nil && ip.IsLoopback() &&
		r.Header.Get("X-Forwarded-Proto") == "https")
	if !secure || "https://"+r.Host != s.CloudPanelOrigin {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "usa la dirección HTTPS configurada"})
		return false
	}
	// Do not accept credentials in URLs, even alongside a valid cookie.
	if r.URL.Query().Has("token") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no envíes el token en la URL"})
		return false
	}
	return true
}
