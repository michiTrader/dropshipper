package dropkiller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"golang.org/x/text/unicode/norm"
)

const Endpoint = "https://app.dropkiller.com/api/mcp"
const Scope = "profile email offline_access"

// Match carries catalog evidence without storing search-only verification flags.
type Match struct {
	store.Candidate
	ScopePending  bool     `json:"por_confirmar,omitempty"`
	CatalogID     string   `json:"-"`
	Excluded      bool     `json:"-"`
	CountryKnown  bool     `json:"-"`
	PlatformKnown bool     `json:"-"`
	Rank          int      `json:"puesto,omitempty"`
	CostSource    string   `json:"fuente_costo,omitempty"`
	Tags          []string `json:"etiquetas,omitempty"`
}

const (
	toolListTimeout = 8 * time.Second
	filterTimeout   = 4 * time.Second
	productTimeout  = 7 * time.Second
	ProposalLimit   = 12
	MinWeeklySales  = 101
	searchPageSize  = 24
	searchLimit     = 60
)

// Search uses the advertised schema so the Motor only sends filters accepted
// by the installed Dropkiller MCP version.
func Search(ctx context.Context, client *dropi.MCPClient, query string, proposals bool) ([]Match, error) {
	return search(ctx, client, query, proposals, false, 0)
}

// Browse searches Dropi Colombia without applying winner filters.
func Browse(ctx context.Context, client *dropi.MCPClient, query string, page int) ([]Match, error) {
	return search(ctx, client, query, false, true, page)
}

func search(ctx context.Context, client *dropi.MCPClient, query string, proposals, browse bool, page int) ([]Match, error) {
	proposals = proposals && query == ""
	winners := query == "" && !browse
	tools, err := loadSearchTools(ctx, client)
	if err != nil {
		return nil, err
	}
	names := []string{"find_winning_products", "search_products"}
	if query != "" {
		names = []string{"search_products", "semantic_search_products"}
	}
	if browse && query == "" {
		names = []string{"search_products"}
	}
	var searchErr error
	var found []Match
	var gotResponse bool
	var unavailable bool
	var timedOut bool
	var filters catalogFilters
	if needsCatalogFilters(tools, names, query, proposals) {
		filters = loadCatalogFilters(ctx, client, tools)
	}
	for _, name := range names {
		for _, tool := range tools {
			if tool.Name != name {
				continue
			}
			products, err := runSearchTool(ctx, client, tool, query, filters, proposals, browse, page)
			if err != nil {
				var apiErr *dropi.APIError
				if errors.Is(err, dropi.ErrNeedLogin) || ctx.Err() != nil ||
					(errors.As(err, &apiErr) && (apiErr.Status == 403 || apiErr.Status == 429)) {
					if len(found) > 0 {
						return rankCandidates(found, winners), nil
					}
					return nil, err
				}
				timedOut = timedOut || IsTimeout(err)
				unavailable = unavailable || transientSearchError(err)
				searchErr = err
				continue
			}
			gotResponse = true
			found = append(found, products...)
			top := rankCandidates(found, winners)
			if !browse && query != "" && len(top) >= searchPageSize {
				return top, nil
			}
			ready := 0
			for _, product := range top {
				if !product.ScopePending && product.Stock > 0 && product.Sales7d >= MinWeeklySales {
					ready++
				}
			}
			if proposals && ready >= ProposalLimit {
				return top, nil
			}
		}
	}
	if len(found) > 0 {
		return rankCandidates(found, winners), nil
	}
	if timedOut {
		return nil, errors.New("Dropkiller tardó demasiado en responder al buscar productos. El Motor reintentó la consulta. Intenta de nuevo en unos minutos.")
	}
	if unavailable {
		return nil, errors.New("Dropkiller recibió la consulta, pero su buscador falló incluso con menos filtros. Puedes probar con un nombre corto o usar Agregar producto.")
	}
	if searchErr != nil {
		return nil, searchErr
	}
	if gotResponse {
		return []Match{}, nil
	}
	return nil, errors.New("Dropkiller no publicó una herramienta para buscar productos")
}

func loadSearchTools(ctx context.Context, client *dropi.MCPClient) ([]dropi.Tool, error) {
	for range 2 {
		attempt, cancel := context.WithTimeout(ctx, toolListTimeout)
		tools, err := client.Tools(attempt, false)
		cancel()
		if !IsTimeout(err) || ctx.Err() != nil {
			return tools, err
		}
	}
	return nil, errors.New("Dropkiller tardó demasiado en publicar sus herramientas de búsqueda. Prueba de nuevo en unos minutos.")
}

func needsCatalogFilters(tools []dropi.Tool, names []string, query string, proposals bool) bool {
	for _, tool := range tools {
		if slices.Contains(names, tool.Name) {
			_, scope, _ := searchArgs(tool.Schema, query, catalogFilters{}, false, proposals, 0, false)
			if !scope.country || !scope.platform {
				return true
			}
		}
	}
	return false
}

func loadCatalogFilters(ctx context.Context, client *dropi.MCPClient, tools []dropi.Tool) catalogFilters {
	for _, tool := range tools {
		if tool.Name == "list_product_filters" && len(requiredFields(tool.Schema)) == 0 {
			attempt, cancel := context.WithTimeout(ctx, filterTimeout)
			result, err := client.Call(attempt, tool.Name, nil)
			cancel()
			if err == nil {
				return readCatalogFilters(result.JSON())
			}
			break
		}
	}
	return catalogFilters{}
}

func runSearchTool(ctx context.Context, client *dropi.MCPClient, tool dropi.Tool, query string, filters catalogFilters, proposals, browse bool, page int) ([]Match, error) {
	call := func(reduced bool, page int) ([]Match, bool, bool, error) {
		args, scope, err := searchArgs(tool.Schema, query, filters, reduced, proposals, page, browse)
		if page > 0 && !scope.paginated && err == nil {
			return nil, false, false, nil
		}
		if err != nil {
			return nil, false, false, err
		}
		attempt, cancel := context.WithTimeout(ctx, productTimeout)
		defer cancel()
		result, err := client.Call(attempt, tool.Name, args)
		if err != nil {
			return nil, false, false, err
		}
		matchQuery := query
		if browse && tool.Name == "semantic_search_products" {
			matchQuery = ""
		}
		products, hasRows, err := parseCandidates(result.JSON(), scope, matchQuery, browse)
		return products, scope.paginated, hasRows, err
	}
	reduced := false
	start := max(0, page-1)
	products, paginated, hasRows, err := call(reduced, start)
	if retrySearchError(err) && ctx.Err() == nil {
		reduced = true
		products, paginated, hasRows, err = call(reduced, start)
	}
	if page > 0 {
		return products, err
	}
	target, maxPages := searchLimit, 4
	if query == "" && !browse {
		target, maxPages = 2*ProposalLimit, 3
	}
	for page := 1; paginated && hasRows && err == nil && len(products) < target && page < maxPages && ctx.Err() == nil; page++ {
		next, _, moreRows, pageErr := call(reduced, page)
		if pageErr != nil {
			break
		}
		hasRows = moreRows
		products = rankCandidates(append(products, next...), query == "" && !browse)
	}
	return products, err
}

func transientSearchError(err error) bool {
	var apiErr *dropi.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500 && apiErr.Status < 600
	}
	var rpc *dropi.MCPError
	return errors.As(err, &rpc) && (rpc.Code == -32603 || strings.Contains(strings.ToLower(rpc.Message), "internal error"))
}

func retrySearchError(err error) bool {
	var rpc *dropi.MCPError
	return IsTimeout(err) || transientSearchError(err) || errors.As(err, &rpc) && rpc.Code == -32602
}

// IsTimeout recognizes timeouts from either a request deadline or the HTTP transport.
func IsTimeout(err error) bool {
	var timeout net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout()
}

type searchScope struct {
	country, platform     bool
	countryID, platformID string
	paginated             bool
}

type catalogFilters struct{ country, platform string }

func readCatalogFilters(raw []byte) catalogFilters {
	payload, err := decodePayload(raw)
	if err != nil {
		return catalogFilters{}
	}
	row, _ := payload.(map[string]any)
	for _, key := range []string{"data", "result", "filters"} {
		if obj, ok := row[key].(map[string]any); ok {
			row = obj
		}
	}
	return catalogFilters{
		country:  catalogID(row, []string{"countries", "markets", "paises"}, "CO", "COL", "Colombia"),
		platform: catalogID(row, []string{"platforms", "sources", "plataformas"}, "Dropi"),
	}
}

func catalogID(row map[string]any, keys []string, aliases ...string) string {
	row = fields(row)
	for _, key := range keys {
		items, _ := row[key].([]any)
		for _, item := range items {
			entry, _ := item.(map[string]any)
			entry = fields(entry)
			for _, key := range []string{"code", "slug", "name", "label", "value", "countrycode", "platformname"} {
				if matchesScope(asText(entry[key]), false, aliases...) {
					return label(entry, "id", "value", "countryid", "platformid")
				}
			}
		}
	}
	return ""
}

func searchArgs(schema map[string]any, query string, catalog catalogFilters, reduced, proposals bool, page int, browse bool) (map[string]any, searchScope, error) {
	args := map[string]any{}
	scope := searchScope{countryID: catalog.country, platformID: catalog.platform}
	hasQuery := false
	props, _ := schema["properties"].(map[string]any)
	required := make(map[string]bool)
	for _, key := range requiredFields(schema) {
		if name, ok := key.(string); ok {
			required[name] = true
		}
	}
	limit := searchPageSize
	if reduced {
		limit = 8
	}
	if proposals {
		limit = 2 * ProposalLimit
		if reduced {
			limit = 8
		}
	}
	for key, entry := range props {
		switch normalizedKey(key) {
		case "limit", "pagesize", "perpage", "maxresults", "take", "topk":
			field, _ := entry.(map[string]any)
			limit = boundedCount(filterSchema(field), limit)
		}
	}
	for key, entry := range props {
		field, _ := entry.(map[string]any)
		field = filterSchema(field)
		switch normalizedKey(key) {
		case "country", "countrycode", "countries", "countrycodes", "countryname", "market", "markets", "pais":
			values := []string{"CO", "COL", "Colombia"}
			if normalizedKey(key) == "countryname" || normalizedKey(key) == "pais" {
				values = []string{"Colombia", "CO", "COL"}
			}
			if v, ok := catalogFilterValue(field, catalog.country, values...); ok {
				args[key], scope.country = v, true
			}
		case "countryid", "countryids", "marketid", "marketids":
			if v, ok := catalogFilterValue(field, catalog.country); ok {
				args[key], scope.country = v, true
			}
		case "platform", "platforms", "platformslug", "platformcode", "source", "sources", "plataforma":
			if v, ok := catalogFilterValue(field, catalog.platform, "dropi"); ok && (!reduced || required[key]) {
				args[key], scope.platform = v, true
			}
		case "platformtype":
			if v, ok := catalogFilterValue(field, "", "DROPI"); ok && (!reduced || required[key]) {
				args[key], scope.platform = v, true
			}
		case "platformid", "platformids", "sourceid", "sourceids":
			if v, ok := catalogFilterValue(field, catalog.platform); ok && (!reduced || required[key]) {
				args[key], scope.platform = v, true
			}
		case "query", "q", "search", "searchterm", "searchquery", "keyword", "keywords", "text", "name", "productname", "nombre":
			if query != "" || browse && required[key] {
				if field["type"] == "array" {
					args[key] = []string{}
					if query != "" {
						args[key] = []string{query}
					}
				} else {
					args[key] = query
				}
				hasQuery = true
			}
		case "limit", "pagesize", "perpage", "maxresults", "take", "topk":
			args[key] = limit
		case "page", "pagenumber", "pageindex", "offset", "skip":
			if field["type"] == "integer" || field["type"] == "number" {
				start := 1
				switch normalizedKey(key) {
				case "offset", "skip":
					start = page * limit
				case "pageindex":
					start = page
				default:
					start = page + 1
				}
				args[key], scope.paginated = boundedCount(field, start), true
			}
		case "minsold7d", "minsales7d", "minsales7days", "minsaleslast7d", "minsaleslast7days", "sales7dmin", "sales7dminimum", "minweeklysales", "minventas7d":
			if proposals && (!reduced || required[key]) {
				args[key] = boundedCount(field, MinWeeklySales)
			}
		case "minstock", "stockmin":
			if query == "" && !browse && (!reduced || required[key]) {
				args[key] = boundedCount(field, 1)
			}
		case "instock", "onlyinstock", "hasstock":
			if query == "" && !browse && field["type"] == "boolean" && (!reduced || required[key]) {
				args[key] = true
			}
		case "filters":
			if field["type"] != "object" {
				continue
			}
			// An empty query is also valid for an object that contains only filters.
			nestedQuery := ""
			nestedProps, _ := field["properties"].(map[string]any)
			for name := range nestedProps {
				switch normalizedKey(name) {
				case "query", "q", "search", "searchterm", "searchquery", "keyword", "keywords", "text", "name", "productname", "nombre":
					nestedQuery = query
				}
			}
			nested, nestedScope, err := searchArgs(field, nestedQuery, catalog, reduced, proposals, page, browse)
			if err != nil {
				return nil, scope, err
			}
			args[key] = nested
			scope.country = scope.country || nestedScope.country
			scope.platform = scope.platform || nestedScope.platform
			scope.paginated = scope.paginated || nestedScope.paginated
			hasQuery = hasQuery || nestedQuery != ""
		}
	}
	if query != "" && !hasQuery {
		return nil, scope, errors.New("la búsqueda de Dropkiller no publicó un campo para el texto")
	}
	for key := range required {
		if _, ok := args[key]; ok {
			continue
		}
		field, _ := props[key].(map[string]any)
		if fallback, ok := field["default"]; ok && key != "" {
			args[key] = fallback
			continue
		}
		return nil, scope, fmt.Errorf("Dropkiller pide el filtro obligatorio %q, que el Motor aún no reconoce", key)
	}
	return args, scope, nil
}

func requiredFields(schema map[string]any) []any {
	fields, _ := schema["required"].([]any)
	return fields
}

func normalizedKey(key string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
}

func catalogFilterValue(field map[string]any, id string, aliases ...string) (any, bool) {
	field = filterSchema(field)
	if field["type"] == "array" {
		item, _ := field["items"].(map[string]any)
		value, ok := catalogFilterValue(item, id, aliases...)
		return []any{value}, ok
	}
	choices, _ := field["enum"].([]any)
	if value, ok := field["const"]; ok {
		choices = []any{value}
	}
	if len(choices) > 0 {
		for _, choice := range choices {
			if matchesScope(asText(choice), false, append(aliases, id)...) {
				return choice, true
			}
		}
		return nil, false
	}
	switch field["type"] {
	case "string", nil:
		if len(aliases) > 0 {
			return aliases[0], true
		}
		return id, id != ""
	case "integer", "number":
		n, err := strconv.ParseInt(id, 10, 64)
		return n, err == nil
	default:
		return nil, false
	}
}

func filterSchema(field map[string]any) map[string]any {
	for _, key := range []string{"anyOf", "oneOf"} {
		options, _ := field[key].([]any)
		for _, option := range options {
			if obj, ok := option.(map[string]any); ok && obj["type"] != "null" {
				return obj
			}
		}
	}
	return field
}

func boundedCount(field map[string]any, value int) int {
	if max, ok := field["maximum"].(float64); ok && float64(value) > max {
		value = int(max)
	}
	if min, ok := field["minimum"].(float64); ok && float64(value) < min {
		value = int(min)
	}
	return value
}

func candidates(raw []byte, scope searchScope, query string) ([]Match, bool, error) {
	return parseCandidates(raw, scope, query, false)
}

func parseCandidates(raw []byte, scope searchScope, query string, browse bool) ([]Match, bool, error) {
	payload, err := decodePayload(raw)
	if err != nil {
		return nil, false, errors.New("Dropkiller no devolvió una lista de productos en un formato compatible")
	}
	if object, ok := payload.(map[string]any); ok {
		if msg := label(fields(object), "error"); msg != "" {
			return nil, false, &dropi.MCPError{Message: msg}
		}
	}
	rows, ok := productRows(payload, 0)
	if !ok {
		return nil, false, errors.New("Dropkiller devolvió un formato de productos que el Motor no reconoce")
	}
	out := make([]Match, 0, len(rows))
	for _, item := range rows {
		row, _ := item.(map[string]any)
		if row == nil {
			continue
		}
		row = fields(row)
		link := label(row, "dropiurl", "platformurl", "externalurl", "producturl", "url", "link", "enlace")
		linkURL, err := url.Parse(link)
		if err != nil || (linkURL.Scheme != "https" && linkURL.Scheme != "http") || linkURL.Host == "" || linkURL.User != nil {
			link = ""
		}
		host := ""
		if link != "" {
			host = strings.ToLower(linkURL.Hostname())
		}
		countryKnown, platformKnown, excluded := verifyMarket(row, scope, host)
		if excluded {
			continue
		}
		name := label(row, "name", "title", "productname", "nombre")
		if name == "" || !matchesQuery(name, query) {
			continue
		}
		stock := number(row, "stock", "currentstock", "availablestock", "stockavailable", "inventory", "availablequantity", "stockquantity", "quantity")
		if stock < 0 {
			stock = groupNumber(row, "inventory", "available", "quantity", "stock")
		}
		sales := weeklySales(row)
		if !browse && query == "" && (stock == 0 || sales == 0) {
			continue
		}
		cost := supplierCost(row, countryKnown)
		provider := label(row, "suppliername", "supplier", "providername", "provider", "proveedor")
		notes := ""
		if provider != "" {
			notes = "Proveedor según Dropkiller: " + provider
		}
		id := label(row, "dropiproductid", "dropiid", "externalproductid", "platformproductid", "externalid")
		catalogID := label(row, "dropkillerproductid", "catalogproductid", "id", "productid")
		pending := !countryKnown || !platformKnown
		research := productResearch(row, name, catalogID, pending)
		if catalogID == "" {
			if id != "" {
				research.Key = "dropkiller:" + id
			} else if provider != "" {
				research.Key += "|" + nameKey(provider)
			}
		}
		match := Match{Candidate: store.Candidate{
			Name: name, Source: "dropkiller", DropiProductID: id, Link: link, Notes: notes,
			Cost: cost, SalePrice: suggestedPrice(row, countryKnown), Stock: stock, Sales7d: sales, Advertisers: -1, Status: store.CandNew,
			Research: research,
		}, ScopePending: pending, CatalogID: catalogID, CountryKnown: countryKnown, PlatformKnown: platformKnown, Tags: productTags(row)}
		if cost > 0 {
			match.CostSource = "Dropkiller"
		}
		out = append(out, match)
	}
	return rankCandidates(out, query == ""), len(rows) > 0, nil
}

func productTags(row map[string]any) []string {
	for _, key := range []string{"tagnames", "tags"} {
		values, _ := row[key].([]any)
		var tags []string
		for _, value := range values {
			if tag := asText(value); tag != "" && !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
		if len(tags) > 0 {
			return tags
		}
	}
	return nil
}

func matchesQuery(name, query string) bool {
	words := func(value string) []string {
		plain := strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, norm.NFD.String(strings.ToLower(value)))
		return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	title := words(name)
	for _, term := range words(query) {
		if slices.Contains([]string{"de", "del", "para", "con", "en", "y"}, term) {
			continue
		}
		if !slices.ContainsFunc(title, func(word string) bool {
			return word == term || word == term+"s" || term == word+"s" || word == term+"es" || term == word+"es"
		}) && !strings.Contains(strings.Join(title, ""), term) {
			return false
		}
	}
	return true
}

func weeklySales(row map[string]any) int {
	sales := salesUnits(row, "soldUnitsLast7Days", "sales7d", "saleslast7days", "sales7days", "saleslast7d", "totalSales7d", "unitsSold7d", "sold7d", "ventas7d", "orders7d")
	if sales < 0 {
		nested, _ := row["sales"].(map[string]any)
		sales = salesUnits(fields(nested), "7d", "7days", "last7days")
	}
	return int(sales)
}

// Dropkiller's recent sales are estimates and can include fractional units.
func salesUnits(row map[string]any, keys ...string) int64 {
	for _, key := range keys {
		value, err := strconv.ParseFloat(asText(row[normalizedKey(key)]), 64)
		if err != nil || math.IsNaN(value) || value < 0 || value >= math.MaxInt64 {
			continue
		}
		if value == 0 {
			return 0
		}
		return int64(max(1, math.Round(value)))
	}
	return -1
}

func verifyMarket(row map[string]any, scope searchScope, host string) (countryKnown, platformKnown, excluded bool) {
	country := label(row, "countrycode", "countryiso2", "countryiso3", "countryname", "country", "market", "pais")
	platform := label(row, "platformtype", "platformname", "platformslug", "platform", "source", "plataforma")
	countryID := label(row, "countryid", "marketid")
	platformID := label(row, "platformid", "sourceid")
	regionSource := normalizedKey(strings.NewReplacer("(", "", ")", "").Replace(platform))
	colombiaInSource := regionSource == "dropicolombia" || regionSource == "dropico"
	dropiHost := host == "dropi.co" || strings.HasSuffix(host, ".dropi.co")
	countryKnown = matchesScope(country, false, "CO", "COL", "Colombia", scope.countryID)
	platformKnown = matchesScope(platform, false, "Dropi", "dropi.co", scope.platformID) || colombiaInSource || dropiHost
	if !countryKnown && identifiableForeignCountry(country) ||
		label(row, "platformtype") != "" && !matchesScope(platform, false, "Dropi") ||
		matchesScope(platform, false, "Mastershop", "DropLatam", "Winpy", "Aliclick", "Shopify", "TikTok Shop", "Mercado Libre", "Amazon") ||
		country == "" && countryID != "" && scope.countryID != "" && countryID != scope.countryID ||
		platform == "" && platformID != "" && scope.platformID != "" && platformID != scope.platformID {
		return false, false, true
	}
	countryKnown = countryKnown || country == "" && (colombiaInSource ||
		countryID == "" && scope.country || countryID != "" && countryID == scope.countryID)
	platformKnown = platformKnown || platform == "" && (platformID == "" && scope.platform ||
		platformID != "" && platformID == scope.platformID)
	return countryKnown, platformKnown, false
}

func identifiableForeignCountry(country string) bool {
	if matchesScope(country, false, "Guatemala", "México", "Mexico", "Ecuador", "Perú", "Peru", "Chile",
		"Argentina", "Brasil", "Brazil", "Panamá", "Panama", "Bolivia", "Uruguay", "Paraguay", "Venezuela",
		"Costa Rica", "República Dominicana", "Estados Unidos", "United States", "España", "Spain") {
		return true
	}
	if len(country) < 2 || len(country) > 3 {
		return false
	}
	if matchesScope(country, false, "NA", "NAN", "UNK", "ALL", "LAT") {
		return false
	}
	for _, letter := range strings.ToUpper(country) {
		if letter < 'A' || letter > 'Z' {
			return false
		}
	}
	return true // An explicit ISO-like country code other than CO/COL.
}

func rankCandidates(products []Match, winners bool) []Match {
	sort.SliceStable(products, func(i, j int) bool {
		a, b := products[i], products[j]
		if a.ScopePending != b.ScopePending {
			return !a.ScopePending
		}
		if !winners {
			return false
		}
		if aScore, bScore := SignalScore(a), SignalScore(b); aScore != bScore {
			return aScore > bScore
		}
		aKnown, bKnown := a.Stock > 0 && a.Sales7d > 0, b.Stock > 0 && b.Sales7d > 0
		if aKnown != bKnown {
			return aKnown
		}
		if a.Sales7d != b.Sales7d {
			return a.Sales7d > b.Sales7d
		}
		return a.Stock > b.Stock
	})
	limit := 2 * ProposalLimit
	if !winners {
		limit = searchLimit
	}
	top := make([]Match, 0, min(limit, len(products)))
	seen := map[string]bool{}
	for _, p := range products {
		key := p.Research.Key
		if p.DropiProductID != "" && !p.ScopePending {
			key = "dropi:" + p.DropiProductID
		}
		if !seen[key] {
			top = append(top, p)
			seen[key] = true
		}
		if len(top) == limit {
			break
		}
	}
	return top
}

func decodePayload(raw []byte) (any, error) {
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("```")) {
		if _, rest, ok := bytes.Cut(raw, []byte("\n")); ok {
			raw = bytes.TrimSpace(bytes.TrimSuffix(rest, []byte("```")))
		}
	}
	var payload any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err := dec.Decode(&payload)
	return payload, err
}

func productRows(payload any, depth int) ([]any, bool) {
	if depth > 4 {
		return nil, false
	}
	switch v := payload.(type) {
	case []any:
		return v, true
	case map[string]any:
		v = fields(v)
		for _, key := range []string{"products", "results", "items", "data", "result", "winners", "winningproducts", "matches", "records", "rows", "ads", "history", "snapshots", "series", "daily"} {
			if rows, ok := productRows(v[key], depth+1); ok {
				return rows, true
			}
		}
	}
	return nil, false
}

func fields(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for k, v := range row {
		out[normalizedKey(k)] = v
	}
	for _, group := range []string{"product", "metrics", "stats", "sales", "inventory"} {
		if nested, ok := out[group].(map[string]any); ok {
			for k, v := range nested {
				key := normalizedKey(k)
				if _, exists := out[key]; !exists {
					out[key] = v
				}
			}
		}
	}
	return out
}

func matchesScope(value string, filtered bool, allowed ...string) bool {
	if value == "" {
		return filtered
	}
	for _, alias := range allowed {
		if strings.EqualFold(value, alias) {
			return true
		}
	}
	return false
}

func label(row map[string]any, keys ...string) string {
	for _, key := range keys {
		v := row[normalizedKey(key)]
		if obj, ok := v.(map[string]any); ok {
			nested := fields(obj)
			for _, name := range []string{"name", "slug", "label", "code"} {
				if s := asText(nested[name]); s != "" {
					return s
				}
			}
		}
		if s := asText(v); s != "" {
			return s
		}
	}
	return ""
}

func number(row map[string]any, keys ...string) int64 {
	for _, key := range keys {
		s := asText(row[normalizedKey(key)])
		if integer, fraction, ok := strings.Cut(s, "."); ok && fraction != "" && strings.Trim(fraction, "0") == "" {
			s = integer
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	return -1
}

func asText(v any) string {
	switch value := v.(type) {
	case string:
		return strings.TrimSpace(value)
	case json.Number:
		return value.String()
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return ""
	}
}

func groupNumber(row map[string]any, group string, keys ...string) int64 {
	nested, _ := row[group].(map[string]any)
	return number(fields(nested), keys...)
}
