package saasauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/saascloud"
	"github.com/michiTrader/dropshipper/motor/internal/saasweb"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

const (
	CallbackPath  = "/auth/google/callback"
	stateCookie   = "__Host-ds_oauth_state"
	sessionCookie = "__Host-ds_saas_session"
	stateLife     = 10 * time.Minute
	sessionLife   = 24 * time.Hour
	maxPending    = 1000
)

type pendingLogin struct {
	nonce, verifier string
	expires         time.Time
}

type Server struct {
	origin              string
	registry            *tenancy.Registry
	provider            Provider
	mu                  sync.Mutex
	pending             map[string]pendingLogin
	cloudVerifier       saascloud.Verifier
	cloudKey            []byte
	webhookSecret       string
	webhookToken        string
	webLink             *saasweb.Service
	pilot               *pilotLogin
	privateTeams        bool
	legacy              *legacyBridge
	realMotorReaders    map[string]RealMotorReader
	realMotorOperations map[string]RealMotorOperations
	testMotorReaders    map[string]TestMotorReader
	testPanelReaders    map[string]TestPanelReader
	autoTestOverview    func(context.Context, string) (store.TestMotorOverview, error)
	autoTestPanel       func(context.Context, string) (store.TestMotorPanel, error)
}

func ValidateOrigin(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(origin, "#") || u.String() != origin {
		return errors.New("SAAS_PUBLIC_ORIGIN debe ser un origen HTTPS exacto")
	}
	return nil
}

func New(origin string, registry *tenancy.Registry, provider Provider) (*Server, error) {
	if err := ValidateOrigin(origin); err != nil {
		return nil, err
	}
	if registry == nil || provider == nil {
		return nil, errors.New("registro o proveedor no configurado")
	}
	return &Server{origin: origin, registry: registry, provider: provider, pending: map[string]pendingLogin{}}, nil
}

func random() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}

func sendJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, code int, message string) {
	sendJSON(w, code, map[string]string{"error": message})
}

func setCookie(w http.ResponseWriter, name, secret string, lifetime time.Duration) {
	cookie := &http.Cookie{
		Name: name, Value: secret, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(lifetime.Seconds()), Expires: time.Now().Add(lifetime),
	}
	if secret == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, cookie)
}

// Handler is intentionally mounted on a separate private listener. No legacy
// panel APIs or legacy business data are served from this account service.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /salud", func(w http.ResponseWriter, r *http.Request) { sendJSON(w, 200, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /saas/{$}", workspaceAsset("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /saas/isolated.js", workspaceAsset("isolated.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/app.js", workspaceAsset("app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/operations.js", workspaceAsset("operations.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/whatsapp.js", workspaceAsset("whatsapp.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/assistant.js", workspaceAsset("assistant.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/inbox.js", workspaceAsset("inbox.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/money.js", workspaceAsset("money.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/styles.css", workspaceAsset("styles.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /saas/manifest.webmanifest", workspaceAsset("manifest.webmanifest", "application/manifest+json"))
	mux.HandleFunc("GET /saas/sw.js", workspaceAsset("sw.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /saas/icon-192.png", workspaceAsset("icon-192.png", "image/png"))
	mux.HandleFunc("GET /saas/icon-512.png", workspaceAsset("icon-512.png", "image/png"))
	for _, weight := range []string{"400", "500", "600", "700"} {
		font := "fonts/barlow-latin-" + weight + "-normal.woff2"
		mux.HandleFunc("GET /saas/"+font, workspaceAsset(font, "font/woff2"))
	}
	mux.HandleFunc("GET /saas/fonts/OFL-Barlow.txt", workspaceAsset("fonts/OFL-Barlow.txt", "text/plain; charset=utf-8"))
	mux.HandleFunc("GET /auth/method", s.authMethod)
	mux.HandleFunc("POST /auth/pilot", s.loginPilot)
	mux.HandleFunc("GET /auth/google/start", s.start)
	mux.HandleFunc("GET "+CallbackPath, s.callback)
	mux.HandleFunc("GET /auth/session", s.session)
	mux.HandleFunc("GET /auth/team/invitations", s.pendingInvites)
	mux.HandleFunc("POST /auth/team/invitations/{invite}", s.acceptInvite)
	mux.HandleFunc("GET /auth/internal/legacy-access", s.legacyAccess)
	mux.HandleFunc("GET /api/workspaces/{id}/team", s.workspaceTeam)
	mux.HandleFunc("POST /api/workspaces/{id}/team/invitations", s.createInvite)
	mux.HandleFunc("DELETE /api/workspaces/{id}/team/invitations/{invite}", s.cancelInvite)
	mux.HandleFunc("DELETE /api/workspaces/{id}/team/members/{member}", s.removeMember)
	mux.HandleFunc("POST /api/workspaces/{id}/team/transfer", s.transferWorkspace)
	mux.HandleFunc("PUT /api/workspaces/{id}/team/name", s.renameWorkspace)
	mux.HandleFunc("DELETE /auth/session", s.logout)
	mux.HandleFunc("GET /api/workspaces", s.listWorkspaces)
	mux.HandleFunc("POST /api/workspaces", s.createWorkspace)
	mux.HandleFunc("GET /api/workspaces/{id}", s.getWorkspace)
	mux.HandleFunc("GET /api/workspaces/{id}/motor/overview", s.testMotorOverview)
	mux.HandleFunc("GET /api/workspaces/{id}/motor/catalog", s.realCatalog)
	mux.HandleFunc("GET /api/workspaces/{id}/motor/conversations", s.realContacts)
	mux.HandleFunc("GET /api/workspaces/{id}/motor/conversations/{contact}/messages", s.realConversation)
	mux.HandleFunc("PUT /api/workspaces/{id}/motor/catalog/{sku}/active", s.realProductActive)
	mux.HandleFunc("POST /api/workspaces/{id}/motor/open", s.openLegacy)
	mux.HandleFunc("GET /saas/motor/{id}/{$}", s.testPanelPage)
	mux.HandleFunc("GET /saas/motor/{id}/data", s.testPanelData)
	mux.HandleFunc("GET /saas/motor/{id}/{asset}", s.testPanelAsset)
	mux.HandleFunc("GET /saas/motor/{id}/fonts/{font}", s.testPanelAsset)
	mux.HandleFunc("GET /api/workspaces/{id}/catalog", s.listCatalog)
	mux.HandleFunc("POST /api/workspaces/{id}/catalog", s.saveCatalog)
	mux.HandleFunc("GET /api/workspaces/{id}/catalog/{item}", s.getCatalog)
	mux.HandleFunc("PUT /api/workspaces/{id}/catalog/{item}", s.saveCatalog)
	mux.HandleFunc("DELETE /api/workspaces/{id}/catalog/{item}", s.archiveCatalog)
	mux.HandleFunc("GET /api/workspaces/{id}/customers", s.listCustomers)
	mux.HandleFunc("POST /api/workspaces/{id}/customers", s.saveCustomer)
	mux.HandleFunc("GET /api/workspaces/{id}/customers/{customer}", s.getCustomer)
	mux.HandleFunc("PUT /api/workspaces/{id}/customers/{customer}", s.saveCustomer)
	mux.HandleFunc("DELETE /api/workspaces/{id}/customers/{customer}", s.archiveCustomer)
	mux.HandleFunc("POST /api/workspaces/{id}/orders", s.createDraftOrder)
	mux.HandleFunc("GET /api/workspaces/{id}/orders", s.listDraftOrders)
	mux.HandleFunc("GET /api/workspaces/{id}/orders/{order}", s.getDraftOrder)
	mux.HandleFunc("GET /api/workspaces/{id}/whatsapp-connections", s.listWhatsApp)
	mux.HandleFunc("POST /api/workspaces/{id}/whatsapp-connections", s.saveWhatsApp)
	mux.HandleFunc("GET /api/workspaces/{id}/whatsapp-connections/{connection}", s.getWhatsApp)
	mux.HandleFunc("PUT /api/workspaces/{id}/whatsapp-connections/{connection}", s.saveWhatsApp)
	mux.HandleFunc("DELETE /api/workspaces/{id}/whatsapp-connections/{connection}", s.disableWhatsApp)
	mux.HandleFunc("PUT /api/workspaces/{id}/whatsapp-connections/{connection}/cloud", s.verifyWhatsAppCloud)
	mux.HandleFunc("GET /api/workspaces/{id}/assistant", s.getAssistant)
	mux.HandleFunc("PUT /api/workspaces/{id}/assistant", s.saveAssistant)
	mux.HandleFunc("GET /api/workspaces/{id}/conversations", s.listConversations)
	mux.HandleFunc("GET /api/workspaces/{id}/conversations/{conversation}/messages", s.listConversationMessages)
	mux.HandleFunc("GET /api/workspaces/{id}/conversations/{conversation}/draft", s.replyDraft)
	mux.HandleFunc("PUT /api/workspaces/{id}/conversations/{conversation}/draft", s.replyDraft)
	mux.HandleFunc("DELETE /api/workspaces/{id}/conversations/{conversation}/draft", s.replyDraft)
	mux.HandleFunc("GET /webhooks/whatsapp", s.webhookChallenge)
	mux.HandleFunc("POST /webhooks/whatsapp", s.webhookReceive)
	mux.HandleFunc("POST /api/workspaces/{id}/whatsapp-connections/{connection}/web", s.startWebLink)
	mux.HandleFunc("GET /api/workspaces/{id}/whatsapp-connections/{connection}/web", s.getWebLink)
	mux.HandleFunc("DELETE /api/workspaces/{id}/whatsapp-connections/{connection}/web", s.cancelWebLink)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/salud" {
			mux.ServeHTTP(w, r)
			return
		}
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(peer)
		secure := r.TLS != nil || (err == nil && ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-Proto") == "https")
		if !secure || "https://"+r.Host != s.origin {
			fail(w, http.StatusForbidden, "usa el origen HTTPS configurado")
			return
		}
		// Only this precise endpoint bypasses browser Origin checks. It authenticates
		// the entire raw request body with the provider app secret before processing.
		if r.URL.Path != "/webhooks/whatsapp" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if r.Header.Get("Origin") != s.origin || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				fail(w, http.StatusForbidden, "origen de solicitud inválido")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	if s.provider == nil {
		fail(w, 404, "método no habilitado")
		return
	}
	state, err := random()
	if err != nil {
		fail(w, 500, "no se pudo iniciar sesión")
		return
	}
	nonce, err := random()
	if err != nil {
		fail(w, 500, "no se pudo iniciar sesión")
		return
	}
	verifier, err := random()
	if err != nil {
		fail(w, 500, "no se pudo iniciar sesión")
		return
	}
	s.mu.Lock()
	now := time.Now()
	for key, p := range s.pending {
		if !p.expires.After(now) {
			delete(s.pending, key)
		}
	}
	if len(s.pending) >= maxPending {
		s.mu.Unlock()
		fail(w, 503, "intenta iniciar sesión más tarde")
		return
	}
	if old, err := r.Cookie(stateCookie); err == nil {
		delete(s.pending, old.Value)
	}
	s.pending[state] = pendingLogin{nonce: nonce, verifier: verifier, expires: now.Add(stateLife)}
	s.mu.Unlock()
	setCookie(w, stateCookie, state, stateLife)
	http.Redirect(w, r, s.provider.AuthorizationURL(state, nonce, verifier), http.StatusSeeOther)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	if s.provider == nil {
		fail(w, 404, "método no habilitado")
		return
	}
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(stateCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		fail(w, 400, "solicitud Google inválida o vencida")
		return
	}
	s.mu.Lock()
	p, found := s.pending[state]
	delete(s.pending, state)
	s.mu.Unlock()
	setCookie(w, stateCookie, "", 0)
	if !found || !p.expires.After(time.Now()) || r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
		fail(w, 400, "acceso cancelado o vencido")
		return
	}
	identity, err := s.provider.Verify(r.Context(), r.URL.Query().Get("code"), p.verifier, p.nonce)
	if err != nil {
		fail(w, 401, "no se pudo verificar la identidad")
		return
	}
	u, err := s.resolveGoogleLogin(r.Context(), identity)
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 403, "Esta cuenta Google no está autorizada para Dropshipper.")
		return
	}
	if err != nil {
		fail(w, 500, "no se pudo guardar la cuenta")
		return
	}
	if old, err := r.Cookie(sessionCookie); err == nil {
		if err := s.registry.RevokeSession(r.Context(), old.Value); err != nil {
			fail(w, 500, "no se pudo renovar la sesión")
			return
		}
	}
	secret, err := s.registry.IssueGoogleSession(r.Context(), u.ID, sessionLife)
	if err != nil {
		fail(w, 500, "no se pudo crear la sesión")
		return
	}
	setCookie(w, sessionCookie, secret, sessionLife)
	if s.legacy != nil {
		clearLegacyCookie(w)
	}
	// Fixed internal destination: no caller-controlled redirect.
	http.Redirect(w, r, "/saas/", http.StatusSeeOther)
}

func (s *Server) user(w http.ResponseWriter, r *http.Request) (tenancy.User, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		fail(w, 401, "inicia sesión")
		return tenancy.User{}, false
	}
	u, err := s.registry.SessionUser(r.Context(), cookie.Value)
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 401, "sesión vencida")
		return tenancy.User{}, false
	}
	if err != nil {
		fail(w, 500, "no se pudo comprobar la sesión")
		return tenancy.User{}, false
	}
	if s.pilot != nil {
		if u.ID != s.pilot.owner.ID {
			allowed, e := s.registry.TeamUser(r.Context(), u.ID)
			if e != nil {
				fail(w, 500, "no se pudo comprobar la sesión")
				return tenancy.User{}, false
			}
			if !s.privateTeams || !allowed {
				fail(w, 401, "sesión no válida para este piloto")
				return tenancy.User{}, false
			}
		}
	} else {
		pilot, err := s.registry.IsPilotOwner(r.Context(), u.ID)
		if err != nil {
			fail(w, 500, "no se pudo comprobar la sesión")
			return tenancy.User{}, false
		}
		team, e := s.registry.TeamUser(r.Context(), u.ID)
		if e != nil {
			fail(w, 500, "no se pudo comprobar la sesión")
			return tenancy.User{}, false
		}
		if pilot || team {
			fail(w, 401, "sesión no válida para este modo")
			return tenancy.User{}, false
		}
	}
	return u, true
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if u, ok := s.user(w, r); ok {
		enabled := false
		if s.privateTeams {
			c, _ := r.Cookie(sessionCookie)
			enabled, _ = s.registry.GoogleSession(r.Context(), c.Value, u.ID)
		}
		sendJSON(w, 200, struct {
			tenancy.User
			Team bool `json:"equipo"`
		}{u, enabled})
	}
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.registry.RevokeSession(r.Context(), cookie.Value); err != nil {
			fail(w, 500, "no se pudo cerrar la sesión")
			return
		}
	}
	setCookie(w, sessionCookie, "", 0)
	if s.legacy != nil {
		clearLegacyCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	workspaces, err := s.registry.Workspaces(r.Context(), u.ID)
	if err != nil {
		fail(w, 500, "no se pudieron recuperar los negocios")
		return
	}
	sendJSON(w, 200, workspaces)
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     string `json:"nombre"`
		Type     string `json:"tipo"`
		Currency string `json:"moneda"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil || decoder.Decode(new(any)) != io.EOF {
		fail(w, 400, "datos de negocio inválidos")
		return
	}
	create := s.registry.CreateWorkspace
	if s.autoTestOverview != nil {
		create = s.registry.CreatePilotWorkspaceWithTestMotor
	}
	workspace, err := create(r.Context(), u.ID, in.Name, in.Type, in.Currency)
	if errors.Is(err, tenancy.ErrTestMotorCapacity) {
		fail(w, 409, "El piloto permite hasta ocho Motores de pruebas.")
		return
	}
	if err != nil {
		fail(w, 400, "no se pudo crear el negocio")
		return
	}
	sendJSON(w, 201, workspace)
}

func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	workspace, err := s.registry.Workspace(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "negocio no encontrado")
		return
	}
	if err != nil {
		fail(w, 500, "no se pudo recuperar el negocio")
		return
	}
	sendJSON(w, 200, workspace)
}
