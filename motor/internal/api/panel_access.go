package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const panelCookie = "ds_panel_session"
const panelSessionLife = 90 * 24 * time.Hour

// Local recovery requires a direct loopback connection and a loopback Host.
// A tunnel or a domain resolving to loopback cannot recover administrator access.
func localPanelRequest(r *http.Request) bool {
	if !isLocal(r) {
		return false
	}
	u, err := url.Parse("http://" + r.Host)
	if err != nil {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

func samePanelOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	from := r.Header.Get("Origin")
	return from == "" || from == origin(r)
}

func panelSignature(token, payload string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("dropshipper-panel-session:" + payload))
	return hex.EncodeToString(mac.Sum(nil))
}

// The current administrator token signs sessions, so changing it also revokes
// sessions on other devices. The cookie never contains the administrator token.
func (s *Server) validPanelSession(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	c, err := r.Cookie(panelCookie)
	if err != nil {
		return false
	}
	payload, signature, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	expires, err := strconv.ParseInt(payload, 10, 64)
	if err != nil || expires <= time.Now().Unix() {
		return false
	}
	return hmac.Equal([]byte(signature), []byte(panelSignature(token, payload)))
}

func setPanelSession(w http.ResponseWriter, r *http.Request, token string) {
	c := &http.Cookie{
		Name: panelCookie, Path: "/", HttpOnly: true,
		Secure: strings.HasPrefix(origin(r), "https://"), SameSite: http.SameSiteStrictMode,
		MaxAge: -1, Expires: time.Unix(1, 0),
	}
	if token != "" {
		c.Expires = time.Now().Add(panelSessionLife)
		c.MaxAge = int(panelSessionLife.Seconds())
		payload := strconv.FormatInt(c.Expires.Unix(), 10)
		c.Value = payload + "." + panelSignature(token, payload)
	}
	http.SetCookie(w, c)
	w.Header().Set("Cache-Control", "no-store")
}

func (s *Server) panelLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.TeamAccess {
		if s.requireTeamAccess(w, r) {
			setPanelSession(w, r, "")
			writeJSON(w, 200, map[string]bool{"ok": true, "local": false})
		}
		return
	}
	if !samePanelOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "abre el acceso desde el panel"})
		return
	}
	token := s.Settings.AdminToken()
	if !s.cloudPanelRequest(w, r) {
		return
	}
	if s.CloudPanelOrigin != "" && !strongCloudToken(token) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "acceso de nube no configurado"})
		return
	}
	local := s.CloudPanelOrigin == "" && localPanelRequest(r)
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !local && (token == "" || (!s.validPanelSession(r, token) && subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1)) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":          "escribe el token de acceso. Si lo olvidaste, abre http://localhost:8080 en el computador del Motor y crea uno nuevo en Conexiones.",
			"requiere_token": true, "sin_token": token == "",
			"enlace_saas_privado": s.PrivatePilotBridgeKey != "",
		})
		return
	}
	setPanelSession(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "local": local})
}

func (s *Server) panelLogout(w http.ResponseWriter, r *http.Request) {
	if !s.cloudPanelRequest(w, r) {
		return
	}
	if !samePanelOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cierra la sesión desde el panel"})
		return
	}
	setPanelSession(w, r, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
