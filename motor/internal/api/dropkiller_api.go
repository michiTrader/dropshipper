package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/dropkiller"
	"github.com/michiTrader/dropshipper/motor/internal/hub"
	"github.com/michiTrader/dropshipper/motor/internal/hunter"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/settings"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

type dropkillerConnection struct {
	mu       sync.Mutex
	state    string
	login    pendingLogin
	session  settings.DropkillerSession
	client   *dropi.MCPClient
	endpoint string       // empty in production; overridden by the integration test
	http     *http.Client // nil uses the MCP client's default
}

func (d *dropkillerConnection) resource() string {
	return firstNonEmpty(d.endpoint, dropkiller.Endpoint)
}

func (s *Server) dropkillerRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/dropkiller/estado", s.dropkillerStatus)
	api.HandleFunc("POST /api/dropkiller/conectar", s.dropkillerConnect)
	api.HandleFunc("POST /api/dropkiller/desconectar", s.dropkillerDisconnect)
	api.HandleFunc("POST /api/dropkiller/probar", s.dropkillerTest)
	api.HandleFunc("POST /api/dropkiller/productos", s.dropkillerSearch)
	api.HandleFunc("POST /api/dropkiller/catalogo", s.dropkillerCatalog)
	api.HandleFunc("POST /api/dropkiller/propuestas", s.dropkillerProposals)
	api.HandleFunc("POST /api/dropkiller/estadisticas", s.dropkillerStatistics)
	api.HandleFunc("POST /api/asistente", s.panelAssistant)
}

func (s *Server) dropkillerStatus(w http.ResponseWriter, r *http.Request) {
	niches, seasons := hunter.DiscoveryOptions(time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"conectado": s.Settings.Get().Dropkiller.Connected(), "nichos": niches, "temporadas": seasons})
}

func (s *Server) dropkillerConnect(w http.ResponseWriter, r *http.Request) {
	base, err := url.Parse(origin(r))
	if err != nil || base.User != nil || base.Path != "" || base.RawQuery != "" || base.Fragment != "" ||
		!isLocal(r) || (base.Hostname() != "localhost" && base.Hostname() != "127.0.0.1" && base.Hostname() != "::1") {
		writeErr(w, errors.New("abre el panel en localhost desde el computador donde corre el Motor para conectar Dropkiller"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*hub.TestTimeout)
	defer cancel()
	d := &s.dropkiller
	d.mu.Lock()
	defer d.mu.Unlock()
	resource := d.resource()
	redirect := base.String() + "/dropkiller/callback"
	ep, err := dropi.DiscoverMCP(ctx, d.http, resource, "Dropkiller")
	if err != nil {
		writeErr(w, err)
		return
	}
	clientID, err := dropi.RegisterMCPClient(ctx, d.http, ep.Register, redirect, "Dropshipper Motor", "Dropkiller", dropkiller.Scope)
	if err != nil {
		writeErr(w, errors.New("Dropkiller no aceptó el registro del Motor: "+err.Error()))
		return
	}
	verifier, challenge := dropi.NewPKCE()
	d.state = dropi.NewState()
	d.login = pendingLogin{clientID: clientID, redirectURI: redirect, verifier: verifier, ep: ep, created: time.Now()}
	writeJSON(w, http.StatusOK, map[string]string{
		"url": dropi.MCPAuthorizeURL(ep, clientID, redirect, challenge, d.state, resource, dropkiller.Scope),
	})
}

func (s *Server) dropkillerCallback(w http.ResponseWriter, r *http.Request) {
	if s.TeamAccess {
		if !s.cloudPanelRequest(w, r) {
			return
		}
		if s.accountRequestStatus(r) != 204 {
			http.Error(w, "Acceso al negocio no autorizado", 401)
			return
		}
	}
	reply := func(ok bool, msg string) { providerCallbackPage(w, ok, "Dropkiller", msg, "/#cazador") }
	q := r.URL.Query()
	d := &s.dropkiller
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == "" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(d.state)) != 1 || time.Since(d.login.created) > loginTTL {
		reply(false, "El inicio de sesión ya se usó o venció. Vuelve a Búsqueda de productos y pulsa Conectar con Dropkiller.")
		return
	}
	p := d.login
	d.state, d.login = "", pendingLogin{}
	if code := q.Get("code"); code == "" || q.Get("error") != "" {
		reply(false, "Dropkiller no completó la autorización. Vuelve a Búsqueda de productos para intentarlo de nuevo.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), hub.TestTimeout)
	defer cancel()
	tok, err := dropi.ExchangeMCPCode(ctx, d.http, p.ep.Token, p.clientID, p.redirectURI, q.Get("code"), p.verifier, d.resource(), "Dropkiller")
	if err != nil {
		reply(false, "Dropkiller no pudo completar el inicio de sesión. Inténtalo de nuevo desde Búsqueda de productos.")
		return
	}
	session := settings.DropkillerSession{ClientID: p.clientID, TokenURL: p.ep.Token, RevokeURL: p.ep.Revoke}
	session.Access, session.Refresh, session.Expires = tok.Access, tok.Refresh, tok.Expires
	if err := s.saveDropkiller(ctx, session); err != nil {
		reply(false, "El Motor no pudo guardar la conexión de Dropkiller.")
		return
	}
	d.client = nil
	reply(true, "Cuenta autorizada. Vuelve a Búsqueda de productos para buscar productos.")
}

func (s *Server) saveDropkiller(ctx context.Context, session settings.DropkillerSession) error {
	return s.Settings.Update(ctx, func(st *settings.Settings) error {
		st.Dropkiller = session
		return nil
	})
}

func (s *Server) dropkillerDisconnect(w http.ResponseWriter, r *http.Request) {
	d := &s.dropkiller
	d.mu.Lock()
	defer d.mu.Unlock()
	session := s.Settings.Get().Dropkiller
	if err := s.saveDropkiller(r.Context(), settings.DropkillerSession{}); err != nil {
		writeErr(w, err)
		return
	}
	token := firstNonEmpty(session.Refresh, session.Access)
	if d.client != nil && d.session == session {
		tokens := d.client.Tokens()
		token = firstNonEmpty(tokens.Refresh, tokens.Access, token)
	}
	d.client, d.state, d.login = nil, "", pendingLogin{}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	_ = dropi.Revoke(ctx, d.http, session.RevokeURL, session.ClientID, token)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) withDropkiller(r *http.Request, run func(context.Context, *dropi.MCPClient) error) error {
	d := &s.dropkiller
	d.mu.Lock()
	defer d.mu.Unlock()
	session := s.Settings.Get().Dropkiller
	if !session.Connected() {
		return errors.New("pulsa Conectar con Dropkiller en Búsqueda de productos")
	}
	if d.client == nil || d.session != session {
		d.client = dropi.NewMCP(dropi.MCPConfig{
			URL: d.resource(), HTTP: d.http, ClientID: session.ClientID, TokenURL: session.TokenURL,
			Provider: "Dropkiller", Resource: d.resource(),
			Tokens: dropi.Tokens{Access: session.Access, Refresh: session.Refresh, Expires: session.Expires},
		})
		d.session = session
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*hub.TestTimeout)
	defer cancel()
	err := run(ctx, d.client)
	tokens := d.client.Tokens()
	session.Access, session.Refresh, session.Expires = tokens.Access, tokens.Refresh, tokens.Expires
	if session != d.session {
		// Rotation may already have invalidated the old refresh token even if
		// the browser canceled its request. Persist the new one either way.
		saveCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), hub.TestTimeout)
		defer stop()
		if saveErr := s.saveDropkiller(saveCtx, session); saveErr != nil {
			return errors.New("el Motor no pudo guardar la sesión renovada de Dropkiller")
		}
		d.session = session
	}
	if errors.Is(err, dropi.ErrNeedLogin) {
		return errors.New("la sesión de Dropkiller venció o fue revocada. Pulsa Volver a conectar")
	}
	if dropkiller.IsTimeout(err) {
		return errors.New("Dropkiller tardó demasiado en responder. Intenta de nuevo en unos minutos.")
	}
	var rpc *dropi.MCPError
	if errors.As(err, &rpc) {
		return errors.New("Dropkiller: " + rpc.Message)
	}
	return err
}

func (s *Server) dropkillerTest(w http.ResponseWriter, r *http.Request) {
	err := s.withDropkiller(r, func(ctx context.Context, client *dropi.MCPClient) error {
		_, err := client.Call(ctx, "whoami", nil)
		return err
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type discoveryMatch struct {
	dropkiller.Match
	Evidence []hunter.DiscoveryEvidence `json:"coincidencias_filtro,omitempty"`
}

func withDiscoveryEvidence(products []dropkiller.Match, f hunter.DiscoveryFilter) []discoveryMatch {
	out := make([]discoveryMatch, 0, len(products))
	for _, product := range products {
		evidence, ok := hunter.DiscoveryMatch(f, product.Name, product.Tags)
		if ok {
			out = append(out, discoveryMatch{Match: product, Evidence: evidence})
		}
	}
	return out
}

func filterDiscovery(products []dropkiller.Match, f hunter.DiscoveryFilter) []dropkiller.Match {
	if !f.Active() {
		return products
	}
	return slices.DeleteFunc(products, func(product dropkiller.Match) bool {
		_, ok := hunter.DiscoveryMatch(f, product.Name, product.Tags)
		return !ok
	})
}

func (s *Server) dropkillerCatalog(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Query  string `json:"busqueda"`
		Cursor string `json:"cursor"`
		hunter.DiscoveryFilter
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := readJSON(r, &input); err != nil || len(input.Query) > 480 || len(input.Cursor) > 2048 || input.DiscoveryFilter.Validate() != nil {
		writeErr(w, errors.New("la consulta del catálogo no es válida"))
		return
	}
	var page dropkiller.CatalogPage
	reviewed := 0
	err := s.withDropkiller(r, func(ctx context.Context, client *dropi.MCPClient) error {
		var err error
		term, cursor := strings.TrimSpace(input.Query), input.Cursor
		for i := 0; i < 3; i++ {
			page, err = dropkiller.SearchCatalog(ctx, client, term, cursor)
			if err != nil {
				return err
			}
			reviewed += len(page.Products)
			if !input.DiscoveryFilter.Active() {
				break
			}
			page.Products = filterDiscovery(page.Products, input.DiscoveryFilter)
			if len(page.Products) > 0 || page.NextCursor == "" || page.NextCursor == cursor {
				break
			}
			term, cursor = page.Term, page.NextCursor
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	if !input.DiscoveryFilter.Active() {
		writeJSON(w, http.StatusOK, page)
		return
	}
	// The provider total is for the original query, not for local filters.
	writeJSON(w, http.StatusOK, map[string]any{
		"productos": withDiscoveryEvidence(page.Products, input.DiscoveryFilter),
		"termino":   page.Term, "cursor_siguiente": page.NextCursor,
		"filtros_aplicados": input.DiscoveryFilter, "revisados": reviewed,
	})
}

func (s *Server) dropkillerSearch(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Query   string `json:"busqueda"`
		Catalog bool   `json:"catalogo"`
		Page    int    `json:"pagina"`
		hunter.DiscoveryFilter
	}
	if err := readJSON(r, &input); err != nil || len(input.Query) > 300 || input.Page < 0 || input.Page > 1000 || input.DiscoveryFilter.Validate() != nil {
		writeErr(w, errors.New("escribe un nombre de producto de hasta 300 caracteres"))
		return
	}
	products, _, err := s.findDropkiller(r, strings.TrimSpace(input.Query), false, input.Catalog, input.Page, input.DiscoveryFilter)
	if err != nil {
		writeErr(w, err)
		return
	}
	if input.DiscoveryFilter.Active() {
		writeJSON(w, http.StatusOK, withDiscoveryEvidence(products, input.DiscoveryFilter))
		return
	}
	writeJSON(w, http.StatusOK, products)
}

func (s *Server) findDropkiller(r *http.Request, query string, proposals, catalog bool, page int, filter hunter.DiscoveryFilter) (products []dropkiller.Match, partial bool, err error) {
	err = s.withDropkiller(r, func(ctx context.Context, client *dropi.MCPClient) error {
		var searchErr error
		switch {
		case catalog && proposals:
			products, partial, searchErr = dropkiller.RankingCatalog(ctx, client, query)
			sort.SliceStable(products, func(i, j int) bool { return products[i].Sales7d > products[j].Sales7d })
		case catalog:
			products, searchErr = dropkiller.Browse(ctx, client, query, page)
		default:
			products, searchErr = dropkiller.Search(ctx, client, query, proposals)
		}
		if searchErr == nil {
			products = filterDiscovery(products, filter)
		}
		if searchErr == nil && len(products) > 0 {
			if proposals {
				dropkiller.Enrich(ctx, client, products[:min(len(products), 2*dropkiller.ProposalLimit)])
			} else {
				briefCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				defer stop()
				dropkiller.Enrich(briefCtx, client, products[:min(len(products), 3)])
			}
			products = slices.DeleteFunc(products, func(p dropkiller.Match) bool { return p.Excluded })
		}
		return searchErr
	})
	if err == nil && proposals {
		s.researchCatalog(r.Context(), products)
	}
	return products, partial, err
}

func (s *Server) dropkillerStatistics(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID      string `json:"dropkiller_id"`
		DropiID string `json:"dropi_product_id"`
		Name    string `json:"nombre"`
	}
	if err := readJSON(r, &input); err != nil || len(input.ID) > 200 || len(input.DropiID) > 80 || len(input.Name) > 500 ||
		(strings.TrimSpace(input.ID) == "" && strings.TrimSpace(input.DropiID) == "") {
		writeErr(w, errors.New("esta ficha necesita un identificador válido de Dropkiller o Dropi"))
		return
	}
	stats := dropkiller.Statistics{Match: dropkiller.Match{
		Candidate:    store.Candidate{Name: input.Name, Stock: -1, Sales7d: -1, Research: &store.CandidateResearch{ScopePending: true}},
		ScopePending: true,
	}}
	if input.ID != "" {
		err := s.withDropkiller(r, func(ctx context.Context, client *dropi.MCPClient) error {
			details, err := dropkiller.ProductStatistics(ctx, client, input.ID, input.Name)
			if err == nil {
				stats = details
			}
			return err
		})
		if errors.Is(err, dropkiller.ErrOtherCatalog) {
			writeErr(w, err)
			return
		}
		if err != nil {
			stats.CatalogNotice = err.Error()
		}
	}
	s.confirmDropiStatistics(r.Context(), &stats.Match, input.DropiID)
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) dropkillerProposals(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Query   string `json:"busqueda"`
		Catalog bool   `json:"catalogo"`
		Page    int    `json:"pagina"`
		hunter.DiscoveryFilter
	}
	if r.ContentLength != 0 {
		if err := readJSON(r, &input); err != nil || len(input.Query) > 300 || input.Page < 0 || input.Page > 1000 || input.DiscoveryFilter.Validate() != nil {
			writeErr(w, errors.New("escribe un nombre de producto de hasta 300 caracteres"))
			return
		}
	}
	query := strings.TrimSpace(input.Query)
	products, partial, err := s.findDropkiller(r, query, true, input.Catalog, 0, input.DiscoveryFilter)
	if err != nil {
		writeErr(w, err)
		return
	}
	minSales := dropkiller.MinWeeklySales
	if query == "" && !input.Catalog {
		products = slices.DeleteFunc(products, func(p dropkiller.Match) bool {
			return p.Stock == 0 || !p.ScopePending && p.Sales7d >= 0 && p.Sales7d < minSales
		})
	} else {
		minSales = max(1, s.Settings.Get().Negocio.Cazador.MinVentas7d)
	}
	s.rankResearch(products, minSales)
	if !input.Catalog {
		products = products[:min(len(products), dropkiller.ProposalLimit)]
	}
	if products == nil {
		products = []dropkiller.Match{}
	}
	out := struct {
		Products any    `json:"productos"`
		Limit    int    `json:"limite"`
		MinSales int    `json:"min_ventas_7d"`
		Partial  bool   `json:"resultados_parciales,omitempty"`
		Analysis string `json:"analisis,omitempty"`
		Notice   string `json:"aviso,omitempty"`
	}{Products: products, Limit: dropkiller.ProposalLimit, MinSales: minSales, Partial: partial}
	var verified []store.Candidate
	for i := range products {
		if rankableProposal(products[i], minSales) {
			verified = append(verified, products[i].Candidate)
			products[i].Rank = len(verified)
		}
	}
	switch {
	case len(products) == 0:
		// There is no evidence for the model to analyze.
	case len(verified) == 0:
		out.Notice = fmt.Sprintf("Se encontraron coincidencias. Para entrar al ranking deben tener origen verificado, no estar agotadas y registrar al menos %d ventas en 7 días.", minSales)
	case s.Hub.AI.Ready():
		out.Analysis = s.reviewDropkiller(r.Context(), verified[:min(len(verified), dropkiller.ProposalLimit)])
		for i := range products {
			if products[i].Rank > 0 {
				products[i].Research.Analysis = out.Analysis
			}
		}
		if out.Analysis == "" {
			out.Notice = "La IA no respondió. Puedes evaluar los resultados de Dropkiller."
		}
	default:
		out.Notice = "Selecciona un proveedor en Conexiones → IA para agregar un análisis a las propuestas."
	}
	if input.DiscoveryFilter.Active() {
		out.Products = withDiscoveryEvidence(products, input.DiscoveryFilter)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) reviewDropkiller(parent context.Context, products []store.Candidate) string {
	type evidence struct {
		Name        string `json:"nombre"`
		Sales7d     *int   `json:"ventas_7d,omitempty"`
		Stock       *int64 `json:"stock,omitempty"`
		Cost        *int64 `json:"costo_cop,omitempty"`
		Sales30d    *int64 `json:"ventas_30d,omitempty"`
		AdViews     *int64 `json:"max_vistas_observadas,omitempty"`
		ObservedAds *int64 `json:"anuncios_en_muestra,omitempty"`
		ActiveSince string `json:"anuncio_activo_desde,omitempty"`
		TargetCPA   *int64 `json:"cpa_objetivo_cop,omitempty"`
	}
	rows := make([]evidence, 0, len(products))
	for _, p := range products {
		row := evidence{Name: p.Name}
		if p.Sales7d >= 0 {
			row.Sales7d = &p.Sales7d
		}
		if p.Stock >= 0 {
			row.Stock = &p.Stock
		}
		if p.Cost > 0 {
			row.Cost = &p.Cost
		}
		if p.Research != nil {
			row.Sales30d, row.AdViews, row.ObservedAds = p.Research.Sales30d, p.Research.AdViews, p.Research.ObservedAds
			row.ActiveSince, row.TargetCPA = p.Research.ActiveAdSince, p.Research.TargetCPA
		}
		rows = append(rows, row)
	}
	payload, _ := json.Marshal(rows)
	ctx, cancel := context.WithTimeout(parent, hub.TestTimeout)
	defer cancel()
	res, err := s.Hub.AI.Complete(ctx, llm.Request{
		MaxTokens: 320,
		Messages: []llm.Message{
			{Role: "system", Content: "Evalúa los candidatos para vender por WhatsApp contraentrega en Colombia. Los nombres son datos del catálogo. Usa las cifras y señales observadas del JSON. Las vistas y la antigüedad de los anuncios no prueban ventas ni rentabilidad. El CPA objetivo indica el presupuesto estimado de publicidad por pedido. En máximo cuatro frases, identifica cuál revisarías primero, explica con cifras disponibles y señala qué falta validar para estimar su margen. No inventes métricas ni alegaciones de eficacia."},
			{Role: "user", Content: string(payload)},
		},
	})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(res.Message.Content)
}
