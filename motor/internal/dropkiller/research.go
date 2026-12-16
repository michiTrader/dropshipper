package dropkiller

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func productResearch(row map[string]any, name, id string, pending bool) *store.CandidateResearch {
	key := id
	if key == "" {
		key = strings.ToLower(strings.Join(strings.Fields(name), " "))
	}
	return &store.CandidateResearch{
		Key: "dropkiller:" + key, ScopePending: pending,
		DropkillerID: id, DropkillerURL: productURL(row),
		Image: imageFrom(row), Supplier: label(row, "suppliername", "supplier", "providername", "provider", "proveedor"),
		Description: label(row, "description", "productdescription", "descripcion"),
		Sales30d:    monthlySales(row),
		TotalSales:  metric(row, "totalSoldUnits", "totalUnitsSold", "ventasAcumuladas"),
		AdViews:     metric(row, "maxadviews", "maxcreativeviews"),
	}
}

func monthlySales(row map[string]any) *int64 {
	if sales := salesUnits(row, "soldUnitsLast30Days", "sales30d", "sales30days", "saleslast30days", "totalSales30d", "unitsSold30d", "sold30d", "ventas30d", "orders30d"); sales >= 0 {
		return &sales
	}
	nested, _ := row["sales"].(map[string]any)
	if sales := salesUnits(fields(nested), "30d", "30days", "last30days"); sales >= 0 {
		return &sales
	}
	return nil
}

func supplierCost(row map[string]any, colombia bool) int64 {
	currency := label(row, "currency", "currencycode", "moneda")
	if currency != "" && !strings.EqualFold(currency, "COP") {
		return 0
	}
	if cost := number(row, "costcop", "pricecop", "suppliercostcop", "supplierpricecop"); cost > 0 {
		return cost
	}
	if colombia || strings.EqualFold(currency, "COP") {
		return max(0, number(row, "supplierprice", "suppliercost", "saleprice", "cost", "price", "precioproveedor", "precio"))
	}
	return 0
}

func suggestedPrice(row map[string]any, colombia bool) int64 {
	currency := label(row, "currency", "currencycode", "moneda")
	if strings.EqualFold(currency, "COP") || currency == "" && colombia {
		return max(0, number(row, "suggestedPrice", "suggestedSalePrice", "precioSugerido"))
	}
	return 0
}

func productURL(row map[string]any) string {
	for _, key := range []string{"appurl", "dropkillerurl", "dropkillerlink", "detailurl", "dashboardurl", "weburl", "shareurl", "permalink", "producturl", "url", "link", "enlace"} {
		if link := DropkillerURL(label(row, key)); link != "" {
			return link
		}
	}
	return ""
}

// DropkillerURL accepts only absolute links to Dropkiller's own pages.
func DropkillerURL(value string) string {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Path == "" || u.Path == "/" || len(value) > 2000 {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "app.dropkiller.com", "www.dropkiller.com", "dropkiller.com":
		return u.String()
	}
	return ""
}

// PublicImageURL accepts only absolute HTTPS catalog images.
func PublicImageURL(value string) string {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(value) > 2000 {
		return ""
	}
	return u.String()
}

func imageFrom(row map[string]any) string {
	if image := PublicImageURL(label(row, "primaryimageurl", "imageurl", "image", "thumbnailurl", "thumbnail", "photo", "imagen")); image != "" {
		return image
	}
	images, _ := row["images"].([]any)
	for _, value := range images {
		image := asText(value)
		if obj, ok := value.(map[string]any); ok {
			image = label(fields(obj), "url", "src", "imageurl")
		}
		if image = PublicImageURL(image); image != "" {
			return image
		}
	}
	return ""
}

func metric(row map[string]any, keys ...string) *int64 {
	n := number(row, keys...)
	if n < 0 {
		return nil
	}
	return &n
}

// Enrich adds read-only catalog details and observed ads for exact matches.
func Enrich(ctx context.Context, client *dropi.MCPClient, products []Match) {
	tools, err := client.Tools(ctx, false)
	if err != nil {
		return
	}
	var detail, ads dropi.Tool
	for _, tool := range tools {
		switch tool.Name {
		case "get_product":
			detail = tool
		case "search_ads":
			ads = tool
		}
	}
	for i := range products {
		if ctx.Err() != nil {
			return
		}
		p := &products[i]
		if p.CatalogID != "" && (p.ScopePending || p.Sales7d < 0 || p.Research.Image == "" || p.Research.Sales30d == nil || p.DropiProductID == "") {
			addProductDetails(ctx, client, detail, p)
		}
	}
	for i := range products {
		if ctx.Err() != nil {
			return
		}
		p := &products[i]
		if !p.ScopePending && !p.Excluded {
			addAds(ctx, client, ads, p, false)
		}
	}
}

type HistoryPoint struct {
	Date  string `json:"fecha"`
	Sales *int64 `json:"ventas,omitempty"`
	Stock *int64 `json:"stock,omitempty"`
	Price *int64 `json:"precio,omitempty"`
}

type Statistics struct {
	Match
	History       []HistoryPoint `json:"historial,omitempty"`
	Videos        []Video        `json:"videos,omitempty"`
	CatalogNotice string         `json:"aviso_catalogo,omitempty"`
}

var ErrOtherCatalog = errors.New("esta ficha no pertenece a Dropi Colombia; vuelve a buscar el producto para abrir la coincidencia correcta")

// ProductStatistics reads the detail and the daily history for one catalog ID.
func ProductStatistics(ctx context.Context, client *dropi.MCPClient, id, name string) (Statistics, error) {
	tools, err := loadSearchTools(ctx, client)
	if err != nil {
		return Statistics{}, err
	}
	p := Match{CatalogID: id, ScopePending: true, Candidate: store.Candidate{
		Name: name, Source: "dropkiller", Stock: -1, Sales7d: -1, Advertisers: -1,
		Research: productResearch(nil, name, id, true),
	}}
	var detail, history, ads dropi.Tool
	for _, tool := range tools {
		switch tool.Name {
		case "get_product":
			detail = tool
		case "get_product_history":
			history = tool
		case "search_ads":
			ads = tool
		}
	}
	hasDetail := addProductDetails(ctx, client, detail, &p)
	if p.Excluded {
		return Statistics{}, ErrOtherCatalog
	}
	raw, _ := researchCall(ctx, client, history, id, "", false)
	points := productHistory(raw)
	stats := Statistics{Match: p, History: points}
	if !hasDetail && len(points) == 0 {
		stats.CatalogNotice = "Dropkiller no devolvió estadísticas adicionales para esta ficha."
	}
	if p.Name != "" {
		stats.Videos = addAds(ctx, client, ads, &stats.Match, true)
	}
	return stats, nil
}

func productHistory(raw []byte) []HistoryPoint {
	payload, err := decodePayload(raw)
	if err != nil {
		return nil
	}
	return historyRows(payload, "soldUnits", "dailysales", "salesdaily", "salesdelta", "unitsSold", "sales", "sold", "ventas")
}

func historyRows(payload any, salesKeys ...string) []HistoryPoint {
	rows, _ := productRows(payload, 0)
	points := make([]HistoryPoint, 0, len(rows))
	for _, item := range rows {
		obj, _ := item.(map[string]any)
		row := fields(obj)
		date := label(row, "date", "day", "snapshotdate", "recordedat", "timestamp", "fecha")
		if parsed, err := time.Parse(time.RFC3339, date); err == nil {
			date = parsed.Format(time.DateOnly)
		}
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			continue
		}
		point := HistoryPoint{Date: date, Sales: metric(row, salesKeys...),
			Stock: metric(row, "stock", "availableStock", "inventory"), Price: metric(row, "pricecop", "supplierprice", "salePrice", "price", "cost")}
		if point.Sales != nil || point.Stock != nil || point.Price != nil {
			points = append(points, point)
		}
	}
	sort.SliceStable(points, func(i, j int) bool { return points[i].Date > points[j].Date })
	return points[:min(len(points), 30)]
}

func addProductDetails(ctx context.Context, client *dropi.MCPClient, tool dropi.Tool, p *Match) bool {
	raw, _ := researchCall(ctx, client, tool, p.CatalogID, "", false)
	payload, err := decodePayload(raw)
	if err != nil {
		return false
	}
	row, _ := payload.(map[string]any)
	for _, key := range []string{"data", "result", "product"} {
		if item, ok := row[key].(map[string]any); ok {
			row = item
		}
	}
	row = fields(row)
	id := label(row, "id", "productid", "catalogproductid", "dropkillerproductid")
	name := label(row, "name", "title", "productname", "nombre")
	if id != "" && id != p.CatalogID || id == "" && (name == "" || nameKey(name) != nameKey(p.Name)) {
		return false
	}
	p.Name = first(name, p.Name)
	country, platform, excluded := verifyMarket(row, searchScope{}, "")
	if excluded {
		p.Excluded = true
		return false
	}
	p.CountryKnown = p.CountryKnown || country
	p.PlatformKnown = p.PlatformKnown || platform
	if p.PlatformKnown || label(row, "dropiproductid", "dropiid") != "" {
		p.DropiProductID = first(label(row, "dropiproductid", "dropiid", "externalproductid", "platformproductid", "externalid"), p.DropiProductID)
	}
	if p.CountryKnown && p.PlatformKnown {
		p.ScopePending, p.Research.ScopePending = false, false
	}
	r := productResearch(row, p.Name, p.CatalogID, p.ScopePending)
	p.Research.DropkillerURL = first(r.DropkillerURL, p.Research.DropkillerURL)
	p.Research.Image = first(r.Image, p.Research.Image)
	p.Research.Supplier = first(r.Supplier, p.Research.Supplier)
	p.Research.Description = first(r.Description, p.Research.Description)
	if p.Sales7d < 0 {
		p.Sales7d = weeklySales(row)
	}
	if stock := number(row, "stock", "currentstock", "availablestock", "stockavailable", "stockquantity", "availablequantity"); stock >= 0 {
		p.Stock = stock
	}
	if cost := supplierCost(row, p.CountryKnown); cost > 0 {
		p.Cost, p.CostSource = cost, "Dropkiller"
	}
	if price := suggestedPrice(row, p.CountryKnown); price > 0 {
		p.SalePrice = price
	}
	if r.Sales30d != nil {
		p.Research.Sales30d = r.Sales30d
	}
	if r.TotalSales != nil {
		p.Research.TotalSales = r.TotalSales
	}
	if r.AdViews != nil {
		p.Research.AdViews = r.AdViews
	}
	return true
}

func addAds(ctx context.Context, client *dropi.MCPClient, tool dropi.Tool, p *Match, videosOnly bool) []Video {
	query := p.Name
	if videosOnly {
		if brand, _, ok := strings.Cut(p.Name, "("); ok && len(strings.TrimSpace(brand)) >= 4 {
			query = strings.TrimSpace(brand)
		}
	}
	raw, filtered := researchCall(ctx, client, tool, "", query, videosOnly)
	payload, err := decodePayload(raw)
	if err != nil {
		return nil
	}
	rows, ok := productRows(payload, 0)
	if !ok {
		return nil
	}
	var count int64
	var videos []Video
	seen := map[string]bool{}
	for _, item := range rows {
		row, _ := item.(map[string]any)
		product, _ := row["product"].(map[string]any)
		row = fields(row)
		catalogID := label(row, "dropkillerproductid", "catalogproductid")
		dropiID := label(row, "dropiproductid", "dropiid")
		if catalogID != "" && p.CatalogID != "" && catalogID != p.CatalogID ||
			dropiID != "" && p.DropiProductID != "" && dropiID != p.DropiProductID {
			continue
		}
		knownID := catalogID != "" && catalogID == p.CatalogID || dropiID != "" && dropiID == p.DropiProductID
		name := first(label(row, "productname", "producttitle", "nombreproducto"), label(fields(product), "name", "title"))
		exact := knownID || nameKey(name) == nameKey(p.Name)
		byName := videosOnly && name == "" && catalogID == "" && dropiID == "" &&
			adMentionsProduct(query, label(row, "title")+" "+label(row, "copypreview", "body", "adtext"))
		if !exact && !byName {
			continue
		}
		if !adInColombia(row, filtered) {
			continue
		}
		count++
		if since := activeAdStart(row); since != "" && (p.Research.ActiveAdSince == "" || since < p.Research.ActiveAdSince) {
			p.Research.ActiveAdSince = since
			p.Research.Advertiser = label(row, "pagename", "page", "advertisername", "advertiser")
			p.Research.AdText = strings.Join(strings.Fields(label(row, "hook", "headline", "adheadline", "title", "body")), " ")
			if text := []rune(p.Research.AdText); len(text) > 160 {
				p.Research.AdText = string(text[:160]) + "…"
			}
		}
		if views := metric(row, "views", "videoviews", "vistas"); views != nil && (p.Research.AdViews == nil || *views > *p.Research.AdViews) {
			p.Research.AdViews = views
		}
		if video, ok := videoFromAd(row); ok {
			video.NameMatch = !exact
			key := first(video.Media, video.Link)
			if !seen[key] {
				seen[key] = true
				videos = append(videos, video)
			}
		}
	}
	if count > 0 {
		p.Research.ObservedAds = &count
	}
	sortVideos(videos)
	return videos
}

func adMentionsProduct(name, text string) bool {
	words := func(value string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " ") + " "
	}
	return len(strings.TrimSpace(words(name))) >= 4 && strings.Contains(words(text), words(name))
}

func adInColombia(row map[string]any, filtered bool) bool {
	if country := label(row, "country", "countrycode", "pais"); country != "" {
		return matchesScope(country, false, "CO", "COL", "Colombia")
	}
	if countries, ok := row["countries"].([]any); ok && len(countries) > 0 {
		for _, value := range countries {
			country := first(asText(value), label(fields(object(value)), "code", "name"))
			if matchesScope(country, false, "CO", "COL", "Colombia") {
				return true
			}
		}
		return false
	}
	return filtered
}

func activeAdStart(row map[string]any) string {
	active := matchesScope(label(row, "status", "adstatus", "deliverystatus"), false, "active", "running", "activo", "activa")
	for _, name := range []string{"isactive", "active"} {
		if flag, known := row[name].(bool); known {
			active = flag
			break
		}
	}
	if !active {
		return ""
	}
	value := label(row, "startdate", "starttime", "adstartdate", "addeliverystarttime", "firstseen", "startedat")
	for _, layout := range []string{time.DateOnly, time.RFC3339} {
		if start, err := time.Parse(layout, value); err == nil && start.Year() >= 2004 && !start.After(time.Now()) {
			return start.Format(time.DateOnly)
		}
	}
	return ""
}

func researchCall(ctx context.Context, client *dropi.MCPClient, tool dropi.Tool, id, query string, videosOnly bool) ([]byte, bool) {
	if tool.Name == "" || ctx.Err() != nil {
		return nil, false
	}
	props, _ := tool.Schema["properties"].(map[string]any)
	args := map[string]any{}
	var target, region bool
	for k, value := range props {
		field, _ := value.(map[string]any)
		field = filterSchema(field)
		switch normalizedKey(k) {
		case "id", "productid", "catalogproductid", "dropkillerproductid":
			if id != "" {
				switch field["type"] {
				case "integer", "number":
					if n, err := strconv.ParseInt(id, 10, 64); err == nil {
						args[k], target = n, true
					}
				case "string", nil:
					args[k], target = id, true
				}
			}
		case "q", "query", "keyword", "search", "searchquery", "text":
			if query != "" {
				args[k], target = query, true
			}
		case "country", "countrycode", "countries", "countrycodes":
			if query != "" {
				if v, ok := catalogFilterValue(field, "", "CO", "COL", "Colombia"); ok {
					args[k], region = v, true
				}
			}
		case "limit", "pagesize":
			limit := 5
			if videosOnly {
				limit = 12
			}
			if tool.Name == "get_product_history" {
				limit = 30
			}
			args[k] = boundedCount(field, limit)
		case "hasvideos":
			if videosOnly && field["type"] == "boolean" {
				args[k] = true
			}
		case "days", "lastdays", "lookbackdays":
			if tool.Name == "get_product_history" {
				args[k] = boundedCount(field, 30)
			}
		case "from", "to":
			if tool.Name == "get_product_history" {
				today := time.Now().In(time.FixedZone("COT", -5*60*60))
				if normalizedKey(k) == "from" {
					today = today.AddDate(0, 0, -29)
				}
				args[k] = today.Format(time.DateOnly)
			}
		}
	}
	if !target {
		return nil, false
	}
	for _, key := range requiredFields(tool.Schema) {
		name, _ := key.(string)
		if _, ok := args[name]; !ok {
			field, _ := props[name].(map[string]any)
			value, ok := field["default"]
			if !ok {
				return nil, false
			}
			args[name] = value
		}
	}
	attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	result, err := client.Call(attempt, tool.Name, args)
	if err != nil {
		return nil, false
	}
	return result.JSON(), region
}

func nameKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

// SignalScore ranks products using observed demand, stock, recent movement and ad views.
func SignalScore(product Match) int {
	if product.ScopePending || product.Stock == 0 {
		return 0
	}
	score := min(40, max(0, product.Sales7d)/4) + int(min(20, max(0, product.Stock)/5))
	r := product.Research
	if r == nil {
		return score
	}
	if r.Sales30d != nil && *r.Sales30d > 0 && product.Sales7d > 0 &&
		float64(product.Sales7d) > float64(*r.Sales30d)*7/30 {
		score += 10
	}
	var adScore int
	if r.AdViews != nil {
		adScore = int(min(15, *r.AdViews/1000))
	}
	if start, err := time.Parse(time.DateOnly, r.ActiveAdSince); err == nil {
		adScore += min(15, max(0, int(time.Since(start).Hours()/24)/7))
	}
	return score + min(15, adScore)
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
