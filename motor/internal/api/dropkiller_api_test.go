package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/dropkiller"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestDropkillerConnectSearchAndDisconnect(t *testing.T) {
	env := newEnv(t, "")
	const base = "https://dropkiller.test"
	var challenge atomic.Value
	remote := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/api/mcp":
			writeJSON(w, 200, map[string]any{"authorization_servers": []string{base}})
		case "/.well-known/oauth-authorization-server":
			writeJSON(w, 200, map[string]string{
				"authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
				"registration_endpoint": base + "/register", "revocation_endpoint": base + "/revoke",
			})
		case "/register":
			var in struct {
				Redirects []string `json:"redirect_uris"`
				Scope     string   `json:"scope"`
			}
			if err := readJSON(r, &in); err != nil || !slices.Equal(in.Redirects, []string{"http://localhost:8080/dropkiller/callback"}) || in.Scope != dropkiller.Scope {
				t.Errorf("client registration: %+v, %v", in, err)
				w.WriteHeader(400)
				return
			}
			writeJSON(w, 201, map[string]string{"client_id": "dropshipper-test"})
		case "/token":
			switch r.FormValue("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
				if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge.Load() || r.FormValue("code") != "approved" || r.FormValue("resource") != base+"/api/mcp" {
					t.Error("invalid code exchange")
					w.WriteHeader(400)
					return
				}
				writeJSON(w, 200, map[string]string{"access_token": "old-access", "refresh_token": "old-refresh"})
			case "refresh_token":
				if r.FormValue("refresh_token") != "old-refresh" || r.FormValue("resource") != base+"/api/mcp" {
					t.Error("invalid refresh")
					w.WriteHeader(400)
					return
				}
				writeJSON(w, 200, map[string]string{"access_token": "new-access", "refresh_token": "new-refresh"})
			default:
				w.WriteHeader(400)
			}
		case "/revoke":
			if r.FormValue("token") != "new-refresh" {
				t.Error("disconnect did not revoke the rotated token")
			}
			w.WriteHeader(204)
		case "/api/mcp":
			fakeDropkillerMCP(t, w, r)
		default:
			w.WriteHeader(404)
		}
	})
	env.srv.dropkiller.endpoint = base + "/api/mcp"
	var listCalls, slowSearches int
	env.srv.dropkiller.http = &http.Client{Transport: dropkillerTestTransport{
		handler: remote,
		before: func(r *http.Request) error {
			if r.URL.Path != "/api/mcp" || r.GetBody == nil {
				return nil
			}
			body, err := r.GetBody()
			if err != nil {
				return err
			}
			defer body.Close()
			var in struct {
				Method string `json:"method"`
				Params struct {
					Name string `json:"name"`
					Args struct {
						Query string `json:"query"`
					} `json:"arguments"`
				} `json:"params"`
			}
			if err := json.NewDecoder(body).Decode(&in); err != nil {
				return err
			}
			if in.Method == "tools/list" {
				listCalls++
				if listCalls == 1 {
					return context.DeadlineExceeded
				}
			}
			query := in.Params.Args.Query
			if query == "sin respuesta" || query == "Lamparas" && in.Params.Name == "search_products" {
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > 8*time.Second {
					t.Error("product search did not have a separate deadline")
				}
				slowSearches++
				return context.DeadlineExceeded
			}
			return nil
		},
	}}

	start := env.do("POST", "http://localhost:8080/api/dropkiller/conectar", nil)
	if start.Code != 200 {
		t.Fatalf("start OAuth: %+v", start)
	}
	auth, err := url.Parse(start.json(t)["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	q := auth.Query()
	challenge.Store(q.Get("code_challenge"))
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != dropkiller.Scope {
		t.Fatalf("authorization params: %v", q)
	}
	callback := "/dropkiller/callback?code=approved&state=" + url.QueryEscape(q.Get("state"))
	if r := env.do("GET", callback, nil); r.Code != 200 || !strings.Contains(r.Body, "/#cazador") {
		t.Fatalf("callback: %+v", r)
	}
	if r := env.do("GET", callback, nil); r.Code != 400 {
		t.Fatalf("OAuth state accepted twice: %+v", r)
	}
	if r := env.do("POST", "/api/dropkiller/probar", nil); r.Code != 200 {
		t.Fatalf("test the connection: %+v", r)
	}
	if got := env.set.Get().Dropkiller.Refresh; got != "new-refresh" {
		t.Fatalf("the rotated token was not persisted")
	}
	view := env.do("GET", "/api/ajustes", nil)
	if view.Code != 200 || strings.Contains(view.Body, "new-access") || strings.Contains(view.Body, "new-refresh") {
		t.Fatal("settings exposed a token")
	}
	if r := env.do("PUT", "/api/ajustes/negocio", map[string]any{"cazador": map[string]any{"min_ventas_7d": 10}}); r.Code != 200 {
		t.Fatalf("set ranking demand threshold: %s", r.Body)
	}
	ranking := env.do("POST", "/api/dropkiller/propuestas", map[string]any{"busqueda": "carro control", "catalogo": true})
	if ranking.Code != 200 {
		t.Fatalf("catalog ranking: %s", ranking.Body)
	}
	var catalogRanking struct {
		Products []dropkiller.Match `json:"productos"`
		MinSales int                `json:"min_ventas_7d"`
	}
	if err := json.Unmarshal([]byte(ranking.Body), &catalogRanking); err != nil {
		t.Fatal(err)
	}
	products := catalogRanking.Products
	if catalogRanking.MinSales != 10 || len(products) != 4 || products[0].Rank != 1 || products[0].Sales7d != 68 ||
		products[1].Rank != 2 || products[1].Sales7d != 14 || products[2].Rank != 0 || products[3].Rank != 0 {
		t.Fatalf("expected both eligible cars across catalog pages, excluding sold-out and low-sales cars: %+v", catalogRanking)
	}
	filteredCatalog := env.do("POST", "/api/dropkiller/catalogo", map[string]any{"busqueda": "carro control", "nicho": "hogar"})
	if filteredCatalog.Code != 200 {
		t.Fatalf("filtered catalog: %s", filteredCatalog.Body)
	}
	var discoveryPage struct {
		Products []discoveryMatch `json:"productos"`
		Reviewed int              `json:"revisados"`
		Total    int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(filteredCatalog.Body), &discoveryPage); err != nil || len(discoveryPage.Products) != 0 || discoveryPage.Reviewed < 4 || discoveryPage.Total != 0 {
		t.Fatalf("expected no matches after checking paginated cars: %s (%v)", filteredCatalog.Body, err)
	}
	filteredCatalog = env.do("POST", "/api/dropkiller/catalogo", map[string]any{"busqueda": "carro control", "nicho": "ocio"})
	discoveryPage.Products = nil
	if err := json.Unmarshal([]byte(filteredCatalog.Body), &discoveryPage); filteredCatalog.Code != 200 || err != nil || len(discoveryPage.Products) != 2 || len(discoveryPage.Products[0].Evidence) != 1 {
		t.Fatalf("expected an evidenced niche match: %s (%v)", filteredCatalog.Body, err)
	}
	filteredRank := env.do("POST", "/api/dropkiller/propuestas", map[string]any{"busqueda": "carro control", "catalogo": true, "nicho": "ocio"})
	if err := json.Unmarshal([]byte(filteredRank.Body), &discoveryPage); filteredRank.Code != 200 || err != nil || len(discoveryPage.Products) != 4 || len(discoveryPage.Products[0].Evidence) != 1 || discoveryPage.Products[0].Rank != 1 {
		t.Fatalf("filtered ranking lost evidence or rank: %s (%v)", filteredRank.Body, err)
	}
	invalidFilter := env.do("POST", "/api/dropkiller/catalogo", map[string]any{"temporada": "inexistente"})
	if invalidFilter.Code == 200 {
		t.Fatal("unexpected successful request for unknown filter")
	}
	for _, query := range []string{"", "Lámpara", "Lamparas"} {
		r := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": query})
		var list []store.Candidate
		wantCount := 1
		if query == "" {
			wantCount = 2
		}
		if err := json.Unmarshal([]byte(r.Body), &list); r.Code != 200 || err != nil || len(list) != wantCount {
			t.Fatalf("product results: %+v, %v", r, err)
		}
		c := list[0]
		if c.Name != "Lámpara solar" || c.DropiProductID != "734" || c.Source != "dropkiller" || c.Stock != 18 || c.Sales7d != 12 || c.Cost != 25000 {
			t.Fatalf("candidate fields: %+v", c)
		}
		if query == "Lámpara" {
			saved := env.do("POST", "/api/candidatos", c)
			if saved.Code != 200 || saved.json(t)["fuente"] != "dropkiller" {
				t.Fatalf("save imported candidate: %+v", saved)
			}
		}
	}
	if listCalls != 2 || slowSearches != 2 {
		t.Fatalf("expected a bounded retry before fallback: tool lists=%d, searches=%d", listCalls, slowSearches)
	}
	repeated := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": "Lámpara"})
	var productsToSave []dropkiller.Match
	if err := json.Unmarshal([]byte(repeated.Body), &productsToSave); err != nil || len(productsToSave) != 1 {
		t.Fatalf("expected enriched search results: %+v, %v", repeated, err)
	}
	research := productsToSave[0].Research
	if research == nil || research.Image != "https://img.example/lamp.jpg" || research.AdViews == nil || *research.AdViews != 12000 ||
		research.Sales30d == nil || *research.Sales30d != 38 || research.DropkillerID != "dk-lamp" || research.DropkillerURL == "" {
		t.Fatalf("missing research evidence: %+v", research)
	}
	statsResponse := env.do("POST", "/api/dropkiller/estadisticas", map[string]string{"dropkiller_id": "dk-lamp", "nombre": "Lámpara solar"})
	var stats dropkiller.Statistics
	if err := json.Unmarshal([]byte(statsResponse.Body), &stats); statsResponse.Code != 200 || err != nil ||
		len(stats.History) != 1 || stats.History[0].Sales == nil || *stats.History[0].Sales != 0 ||
		stats.History[0].Price == nil || *stats.History[0].Price != 25000 || stats.Research.DropkillerURL != research.DropkillerURL ||
		stats.Sales7d != 12 || stats.Research.TotalSales == nil || *stats.Research.TotalSales != 86 {
		t.Fatalf("expected product statistics and daily history: %+v, %v", statsResponse, err)
	}
	if len(stats.Videos) != 3 || stats.Videos[0].Sales == nil || *stats.Videos[0].Sales != 3 ||
		len(stats.Videos[0].Ages) != 1 || len(stats.Videos[0].History) != 1 || stats.Videos[1].Sales != nil ||
		!stats.Videos[2].NameMatch || stats.Videos[2].Link == "" {
		t.Fatalf("expected exact videos ranked by attributable purchases, with no inferred sales: %+v", stats.Videos)
	}
	more := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": "Shilajit"})
	var variants []dropkiller.Match
	if err := json.Unmarshal([]byte(more.Body), &variants); more.Code != 200 || err != nil || len(variants) != 5 {
		t.Fatalf("expected five distinct variants across pages: %+v, %v", more, err)
	}
	filtered := env.do("POST", "/api/dropkiller/propuestas", map[string]string{"busqueda": "Shilajit"})
	if filtered.Code != 200 || !strings.Contains(filtered.Body, `"puesto":1`) || strings.Contains(filtered.Body, "Lámpara") || strings.Contains(filtered.Body, "Otro producto") {
		t.Fatalf("proposals ignored the entered search: %+v", filtered)
	}
	duplicate := env.do("POST", "/api/candidatos", productsToSave[0])
	savedList := env.do("GET", "/api/candidatos", nil)
	var saved []store.Candidate
	if err := json.Unmarshal([]byte(savedList.Body), &saved); repeated.Code != 200 || duplicate.Code != 200 ||
		err != nil || len(saved) != 1 || saved[0].Research == nil || saved[0].Research.Image != research.Image {
		t.Fatalf("saving twice did not preserve one research snapshot: %s, %v", savedList.Body, err)
	}
	pending := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": "Lámpara sin origen"})
	var matches []dropkiller.Match
	if err := json.Unmarshal([]byte(pending.Body), &matches); pending.Code != 200 || err != nil ||
		len(matches) != 1 || !matches[0].ScopePending || matches[0].Name != "Lámpara sin origen" {
		t.Fatalf("expected a match to verify and no known foreign products: %+v, %v", pending, err)
	}
	timedOut := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": "sin respuesta"})
	if timedOut.Code != 400 || !strings.Contains(timedOut.Body, "Dropkiller tardó demasiado") ||
		strings.Contains(timedOut.Body, "context deadline exceeded") || slowSearches != 6 {
		t.Fatalf("expected a clear message after both tools timed out: %+v, attempts=%d", timedOut, slowSearches)
	}
	failed := env.do("POST", "/api/dropkiller/productos", map[string]string{"busqueda": "sin servicio"})
	if failed.Code != 400 || !strings.Contains(failed.Body, "falló incluso con menos filtros") || strings.Contains(failed.Body, "internal error") {
		t.Fatalf("expected a clear message when both tools fail: %+v", failed)
	}
	ai := llm.NewClient("https://ai.test/v1", "test-key")
	ai.HTTP = &http.Client{Transport: dropkillerTestTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in llm.Request
		if err := readJSON(r, &in); err != nil || len(in.Messages) != 2 ||
			!strings.Contains(in.Messages[1].Content, "Lámpara solar") ||
			strings.Contains(in.Messages[1].Content, "new-access") ||
			strings.Contains(in.Messages[1].Content, "Inventario por confirmar") {
			t.Error("invalid evidence in proposal request")
			w.WriteHeader(400)
			return
		}
		if strings.Contains(in.Messages[0].Content, "borrador de landing") {
			writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]string{
				"content": `{"titular":"Luz para tu espacio","introduccion":"Conoce la lámpara solar del catálogo.","puntos":["<script>texto de prueba</script>"]}`,
			}}}})
			return
		}
		writeJSON(w, 200, map[string]any{"choices": []any{map[string]any{"message": map[string]string{
			"content": "Revisaría la lámpara por sus ventas. Falta cotizar el flete.",
		}}}})
	})}}
	env.srv.Hub.AI.Set(ai, "test-model", nil)
	proposals := env.do("POST", "/api/dropkiller/propuestas", nil)
	if proposals.Code != 200 {
		t.Fatalf("generate proposals: %+v", proposals)
	}
	result := proposals.json(t)
	entries := result["productos"].([]any)
	if result["analisis"] != "Revisaría la lámpara por sus ventas. Falta cotizar el flete." ||
		result["limite"] != float64(12) || len(entries) != 12 {
		t.Fatalf("unexpected proposal: %+v", result)
	}
	for i, entry := range entries {
		p := entry.(map[string]any)
		if p["puesto"] != float64(i+1) || p["ventas_7d"].(float64) <= 100 || p["por_confirmar"] == true {
			t.Fatalf("invalid ranked product at position %d: %v", i+1, p)
		}
	}
	landing := env.do("POST", "/api/candidatos/1/landing", nil)
	if landing.Code != 200 {
		t.Fatalf("generate landing: %+v", landing)
	}
	html, _ := landing.json(t)["html"].(string)
	if !strings.Contains(html, "https://img.example/lamp.jpg") || !strings.Contains(html, "Luz para tu espacio") ||
		strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("unexpected or unsafe landing HTML: %s", html)
	}
	if savedLanding := env.do("GET", "/api/candidatos/1/landing", nil); savedLanding.Code != 200 || savedLanding.json(t)["html"] != html {
		t.Fatalf("landing was not persisted: %+v", savedLanding)
	}
	if r := env.do("POST", "/api/dropkiller/desconectar", nil); r.Code != 200 {
		t.Fatalf("disconnect: %+v", r)
	}
	status := env.do("GET", "/api/dropkiller/estado", nil)
	if status.json(t)["conectado"] != false || env.set.Get().Dropkiller.Connected() {
		t.Fatal("session persisted after disconnect")
	}
}

type dropkillerTestTransport struct {
	handler http.Handler
	before  func(*http.Request) error
}

func (tr dropkillerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if tr.before != nil {
		if err := tr.before(r); err != nil {
			return nil, err
		}
	}
	rec := httptest.NewRecorder()
	tr.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func fakeDropkillerMCP(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.Header.Get("Authorization") != "Bearer new-access" {
		w.WriteHeader(401)
		return
	}
	var in struct {
		ID     int    `json:"id"`
		Method string `json:"method"`
		Params struct {
			Name string         `json:"name"`
			Args map[string]any `json:"arguments"`
		} `json:"params"`
	}
	if err := readJSON(r, &in); err != nil {
		t.Error(err)
		w.WriteHeader(400)
		return
	}
	reply := func(result any) {
		writeJSON(w, 200, map[string]any{"jsonrpc": "2.0", "id": in.ID, "result": result})
	}
	switch in.Method {
	case "initialize":
		reply(map[string]string{"protocolVersion": "2025-11-25"})
	case "notifications/initialized":
		w.WriteHeader(202)
	case "tools/list":
		if got := r.Header.Get("MCP-Protocol-Version"); got != "2025-11-25" {
			t.Errorf("negotiated version was not sent: %q", got)
		}
		props := map[string]any{
			"countryCode": map[string]any{"type": "string", "enum": []string{"CO", "GT"}},
			"platform":    map[string]any{"type": "string", "enum": []string{"Dropi", "Mastershop"}},
			"query":       map[string]any{"type": "string"},
			"limit":       map[string]any{"type": "integer", "maximum": 10},
			"page":        map[string]any{"type": "integer", "minimum": 1},
			"cursor":      map[string]string{"type": "string"},
			"sort":        map[string]string{"type": "string"},
			"order":       map[string]string{"type": "string"},
		}
		schema := map[string]any{"type": "object", "properties": props, "required": []string{"countryCode"}}
		winnerSchema := map[string]any{"type": "object", "properties": map[string]any{
			"limit": map[string]any{"type": "integer", "maximum": 8},
			"page":  map[string]any{"type": "integer", "minimum": 1},
			"filters": map[string]any{"type": "object", "properties": map[string]any{
				"country_id":   map[string]any{"type": "integer"},
				"platform_id":  map[string]any{"type": "integer"},
				"min_sales_7d": map[string]any{"type": "integer"},
			}, "required": []string{"country_id", "platform_id"}},
		}, "required": []string{"filters"}}
		reply(map[string]any{"tools": []any{
			map[string]any{"name": "list_product_filters", "inputSchema": map[string]string{"type": "object"}},
			map[string]any{"name": "find_winning_products", "inputSchema": winnerSchema},
			map[string]any{"name": "search_products", "inputSchema": schema},
			map[string]any{"name": "semantic_search_products", "inputSchema": schema},
			map[string]any{"name": "get_product", "inputSchema": map[string]any{"properties": map[string]any{
				"id": map[string]string{"type": "string"},
			}, "required": []string{"id"}}},
			map[string]any{"name": "get_product_history", "inputSchema": map[string]any{"properties": map[string]any{
				"product_id": map[string]string{"type": "string"}, "days": map[string]string{"type": "integer"},
			}, "required": []string{"product_id", "days"}}},
			map[string]any{"name": "search_ads", "inputSchema": schema},
		}})
	case "tools/call":
		switch in.Params.Name {
		case "whoami":
			reply(map[string]any{"structuredContent": map[string]string{"plan": "advanced"}})
		case "list_product_filters":
			reply(map[string]any{"structuredContent": map[string]any{
				"countries": []any{map[string]any{"id": 7, "code": "CO"}},
				"platforms": []any{map[string]any{"id": 5, "name": "Dropi"}},
			}})
		case "find_winning_products":
			f, _ := in.Params.Args["filters"].(map[string]any)
			if f["country_id"] != float64(7) || f["platform_id"] != float64(5) {
				t.Errorf("catalog filters: %v", f)
			}
			rows := []any{}
			if f["min_sales_7d"] != nil {
				page := int(in.Params.Args["page"].(float64))
				if f["min_sales_7d"] != float64(101) || in.Params.Args["limit"] != float64(8) {
					t.Errorf("winner filters: %v", in.Params.Args)
				}
				for i := (page - 1) * 8; i < min(page*8, 16); i++ {
					name := fmt.Sprintf("Producto %d", i)
					if i == 3 {
						name = "Lámpara solar"
					}
					rows = append(rows, map[string]any{"title": name, "source": "Dropi Colombia", "stock": 30, "sales_7d": 100 + i, "price_cop": 25000})
				}
			}
			reply(map[string]any{"structuredContent": map[string]any{"products": rows}})
		case "get_product":
			reply(map[string]any{"structuredContent": map[string]any{"product": map[string]any{
				"id": "dk-lamp", "name": "Lámpara solar", "platformType": "DROPI", "countryCode": "CO",
				"description": "Lámpara solar del catálogo", "primaryImageUrl": "https://img.example/lamp.jpg",
				"soldUnitsLast7Days": 12, "soldUnitsLast30Days": 38, "totalSoldUnits": 86,
				"appUrl": "https://app.dropkiller.com/test-ficha/dk-lamp",
			}}})
		case "get_product_history":
			if in.Params.Args["product_id"] != "dk-lamp" || in.Params.Args["days"] != float64(30) {
				t.Errorf("history arguments: %v", in.Params.Args)
			}
			reply(map[string]any{"structuredContent": map[string]any{"history": []any{
				map[string]any{"date": "2026-11-16", "soldUnits": 0, "stock": 18, "salePrice": 25000},
			}}})
		case "search_ads":
			reply(map[string]any{"structuredContent": map[string]any{"ads": []any{
				map[string]any{"product_name": "Lámpara solar", "country": "CO", "views": 12000, "is_active": true, "start_date": "2025-08-22",
					"video_url": "https://media.example/first.mp4", "sales": 500},
				map[string]any{"product_name": "Lámpara solar", "country": "CO", "views": 2000, "is_active": false, "start_date": "2024-08-22",
					"video_url": "https://media.example/second.mp4", "attributed_sales": 3,
					"buyer_ages":             []any{map[string]any{"range": "18–34", "buyers": 2}},
					"daily_attributed_sales": []any{map[string]any{"date": "2026-11-16", "sales": 3}}},
				map[string]any{"product_name": "Otro producto", "country": "CO", "views": 999999,
					"video_url": "https://media.example/unrelated.mp4", "attributed_sales": 100},
				map[string]any{"copyPreview": "Prueba nuestra Lámpara solar hoy", "videoUrl": "https://media.example/reference.mp4",
					"externalUrl": "https://www.facebook.com/ads/library/?id=123", "countries": []any{map[string]any{"code": "CO"}}},
				map[string]any{"title": "Lámpara solar", "videoUrl": "https://media.example/foreign.mp4",
					"countries": []any{map[string]any{"code": "GT"}}},
			}}})
		case "search_products", "semantic_search_products":
			args := in.Params.Args
			if args["query"] == "carro control" {
				if in.Params.Name != "search_products" || args["sort"] != "soldUnitsLast7Days" || args["order"] != "desc" {
					t.Errorf("ranking did not use the catalog sales sort: %v", args)
				}
				car := func(id string, sales, stock int) map[string]any {
					return map[string]any{"id": id, "name": "Carro control " + id, "source": "Dropi Colombia", "soldUnitsLast7Days": sales, "stock": stock}
				}
				rows := []any{car("tanque", 68, 60), car("agotado", 42, 0)}
				next := "cars-2"
				if args["cursor"] == "cars-2" {
					rows, next = []any{car("tanque", 68, 60), car("4x4", 14, 28), car("racing", 2, 97)}, ""
				}
				reply(map[string]any{"structuredContent": map[string]any{"data": rows, "pagination": map[string]any{"nextCursor": next, "total": 4}}})
				return
			}
			if args["countryCode"] != "CO" ||
				args["limit"] == float64(10) && args["platform"] != "Dropi" ||
				args["limit"] == float64(8) && args["platform"] != nil ||
				args["limit"] != float64(8) && args["limit"] != float64(10) {
				t.Errorf("search filters: %v", args)
			}
			if args["query"] == "Shilajit" {
				page := int(args["page"].(float64))
				rows := []any{}
				if page <= 2 {
					rows = append(rows, map[string]any{"id": "unrelated", "title": "Otro producto", "source": "Dropi Colombia", "stock": 100, "sales_7d": 300})
					for i := (page - 1) * 3; i < min(page*3, 5); i++ {
						rows = append(rows, map[string]any{"id": fmt.Sprintf("sh-%d", i), "title": "Shilajit resina", "source": "Dropi Colombia", "stock": 18, "sales_7d": 20 + i})
					}
				}
				reply(map[string]any{"structuredContent": map[string]any{"products": rows}})
				return
			}
			if args["page"] != float64(1) && args["query"] != "sin servicio" {
				reply(map[string]any{"structuredContent": map[string]any{"products": []any{}}})
				return
			}
			if args["query"] == "sin servicio" ||
				in.Params.Name == "search_products" && (args["limit"] == float64(10) || args["query"] != nil) {
				reply(map[string]any{"isError": true, "content": []any{map[string]string{
					"type": "text",
					"text": `{"error":"search_products failed with an internal error. Retry once; if it keeps failing, narrow the query (fewer filters, a shorter date range, a smaller limit) or use another tool."}`,
				}}})
				return
			}
			rows := []any{
				map[string]any{"title": "Spray Guatemala", "country_code": "GT", "stock": 19, "sales_7d": 13},
				map[string]any{"title": "Otra plataforma", "platform": "Mastershop", "stock": 20, "sales_7d": 14},
				map[string]any{"title": "Lámpara solar", "platformType": "WINPY", "countryCode": "CO", "stock": 18, "soldUnitsLast7Days": 12},
			}
			if args["query"] == "Lámpara sin origen" {
				rows = append(rows, map[string]any{"title": "Lámpara sin origen", "country": "LATAM", "source": "catálogo", "stock": 2})
			} else {
				rows = append(rows, map[string]any{"id": "dk-lamp", "title": "Lámpara solar", "platform": "Dropi (Colombia)", "external_id": 734, "stock": 18, "sales_7d": 12, "price_cop": 25000})
				if args["query"] == nil {
					rows = append(rows, map[string]any{"title": "Inventario por confirmar", "platform": "catálogo", "stock": 99, "sales_7d": 999})
				}
			}
			reply(map[string]any{"structuredContent": map[string]any{"products": rows}})
		default:
			t.Errorf("unexpected MCP tool: %s", in.Params.Name)
			w.WriteHeader(400)
		}
	default:
		w.WriteHeader(400)
	}
}
