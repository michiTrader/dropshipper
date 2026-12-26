package saasauth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
)

// The existing Motor remains a single-owner application with an independent
// session. No routes or customer records are proxied by the account service.
type legacyBridge struct {
	workspace string
	key       string
	open      func(context.Context) (*http.Cookie, error)
}

func (s *Server) ConfigurePrivateLegacyBridge(ctx context.Context, workspace, key string) error {
	if s.pilot == nil || pilotbridge.ValidateKey(key) != nil || s.autoTestOverview != nil || len(s.testMotorReaders) != 0 {
		return errors.New("el Motor real requiere piloto privado sin trabajadores sintéticos")
	}
	if s.privateTeams {
		ok, err := s.registry.HasPrivateWorkspaceOwner(ctx, workspace)
		if err != nil || !ok {
			return errors.New("negocio real no pertenece al piloto")
		}
	} else {
		w, err := s.registry.Workspace(ctx, s.pilot.owner.ID, workspace)
		if err != nil || w.Role != "owner" {
			return errors.New("negocio real no pertenece al piloto")
		}
	}
	origin, err := url.Parse(s.origin)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirección no permitida") },
	}
	s.legacy = &legacyBridge{workspace: workspace, key: key, open: func(ctx context.Context) (*http.Cookie, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:18080"+pilotbridge.Path, nil)
		if e != nil {
			return nil, e
		}
		req.Host = origin.Host
		req.Header.Set("Origin", s.origin)
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set(pilotbridge.KeyHeader, key)
		res, e := client.Do(req)
		if e != nil {
			return nil, e
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, errors.New("Motor no disponible")
		}
		cookies := res.Cookies()
		if len(cookies) != 1 || !validLegacyCookie(cookies[0]) {
			return nil, errors.New("sesión de Motor inválida")
		}
		return cookies[0], nil
	}}
	return nil
}
func validLegacyCookie(c *http.Cookie) bool {
	return c != nil && c.Name == pilotbridge.CookieName && c.Value != "" && c.Valid() == nil && c.Path == "/" && c.Domain == "" && c.Secure && c.HttpOnly && c.SameSite == http.SameSiteStrictMode && c.Expires.After(time.Now()) && c.MaxAge > 0
}
func (s *Server) legacyFor(ctx context.Context, user, workspace string) bool {
	if s.legacy == nil || s.pilot == nil || workspace != s.legacy.workspace {
		return false
	}
	w, err := s.registry.Workspace(ctx, user, workspace)
	return err == nil && (s.privateTeams && (w.Role == "owner" || w.Role == "member") || !s.privateTeams && user == s.pilot.owner.ID && w.Role == "owner")
}
func (s *Server) openLegacy(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" || !s.legacyFor(r.Context(), u.ID, r.PathValue("id")) {
		fail(w, 404, "Motor real no asignado a este negocio")
		return
	}
	if s.privateTeams {
		if _, ok := s.googleTeamUser(w, r); !ok {
			return
		}
		clearLegacyCookie(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	c, err := s.legacy.open(r.Context())
	if err != nil || !validLegacyCookie(c) {
		fail(w, 503, "No se pudo abrir el Motor real")
		return
	}
	http.SetCookie(w, c)
	w.WriteHeader(http.StatusNoContent)
}
func clearLegacyCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: pilotbridge.CookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
}
