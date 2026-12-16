package dropkiller

import (
	"context"
	"errors"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
)

type CatalogPage struct {
	Products   []Match `json:"productos"`
	NextCursor string  `json:"cursor_siguiente,omitempty"`
	Total      int64   `json:"total,omitempty"`
	Term       string  `json:"termino"`
}

// SearchCatalog follows the cursor advertised by Dropkiller's text search.
func SearchCatalog(ctx context.Context, client *dropi.MCPClient, query, cursor string) (CatalogPage, error) {
	return searchCatalog(ctx, client, query, cursor, query != "")
}

// RankingCatalog reads the same sales-ordered catalog as the panel, following
// its cursor for a bounded sample of candidates.
func RankingCatalog(ctx context.Context, client *dropi.MCPClient, query string) ([]Match, bool, error) {
	var products []Match
	term, cursor := query, ""
	for page := 0; page < 3; page++ {
		result, err := searchCatalog(ctx, client, term, cursor, true)
		if err != nil {
			if len(products) > 0 {
				return products, true, nil
			}
			return nil, false, err
		}
		products = rankCandidates(append(products, result.Products...), false)
		if result.NextCursor == "" {
			return products, false, nil
		}
		if len(products) >= searchLimit {
			break
		}
		term, cursor = result.Term, result.NextCursor
	}
	return products, true, nil
}

func searchCatalog(ctx context.Context, client *dropi.MCPClient, query, cursor string, sortBySales bool) (CatalogPage, error) {
	tools, err := loadSearchTools(ctx, client)
	if err != nil {
		return CatalogPage{}, err
	}
	filters := catalogFilters{}
	if needsCatalogFilters(tools, []string{"search_products"}, query, false) {
		filters = loadCatalogFilters(ctx, client, tools)
	}
	for _, tool := range tools {
		if tool.Name != "search_products" {
			continue
		}
		args, scope, err := searchArgs(tool.Schema, query, filters, false, false, 0, true)
		if err != nil {
			return CatalogPage{}, err
		}
		props, _ := tool.Schema["properties"].(map[string]any)
		for key, schema := range props {
			field, _ := schema.(map[string]any)
			switch normalizedKey(key) {
			case "cursor":
				if cursor != "" && field["type"] == "string" {
					args[key] = cursor
				}
			case "sort":
				if sortBySales {
					if value, ok := catalogFilterValue(field, "", "soldUnitsLast7Days"); ok {
						args[key] = value
					}
				}
			case "order":
				if sortBySales {
					if value, ok := catalogFilterValue(field, "", "desc"); ok {
						args[key] = value
					}
				}
			}
		}
		call := func() ([]byte, error) {
			attempt, cancel := context.WithTimeout(ctx, productTimeout)
			result, err := client.Call(attempt, tool.Name, args)
			cancel()
			if err != nil {
				return nil, err
			}
			return result.JSON(), nil
		}
		raw, err := call()
		if err != nil {
			return CatalogPage{}, err
		}
		term := query
		if cursor == "" && query != "" {
			if payload, err := decodePayload(raw); err == nil {
				rows, _ := productRows(payload, 0)
				short := shorterCatalogQuery(query)
				if len(rows) == 0 && short != "" {
					for key := range args {
						if value, ok := args[key].(string); ok && value == query {
							args[key] = short
						}
					}
					if alternative, err := call(); err == nil {
						raw, term = alternative, short
					}
				}
			}
		}
		products, _, err := parseCandidates(raw, scope, "", true)
		if err != nil {
			return CatalogPage{}, err
		}
		payload, _ := decodePayload(raw)
		obj, _ := payload.(map[string]any)
		pagination, _ := fields(obj)["pagination"].(map[string]any)
		info := fields(pagination)
		next := label(info, "nextCursor")
		total := max(0, number(info, "total"))
		if next == cursor {
			next = ""
		}
		if len(products) != 0 || next != "" || cursor != "" || strings.TrimSpace(query) == "" {
			return CatalogPage{Products: products, NextCursor: next, Total: total, Term: term}, nil
		}
		for _, semantic := range tools {
			if semantic.Name != "semantic_search_products" {
				continue
			}
			matches, err := runSearchTool(ctx, client, semantic, query, filters, false, true, 1)
			return CatalogPage{Products: matches, Term: query}, err
		}
		return CatalogPage{Products: products, Term: query}, nil
	}
	return CatalogPage{}, errors.New("Dropkiller no publicó una herramienta para buscar productos")
}

func shorterCatalogQuery(query string) string {
	var terms []string
	for _, word := range strings.Fields(strings.ToLower(query)) {
		switch word {
		case "a", "al", "de", "del", "con", "en", "para", "y":
			continue
		}
		terms = append(terms, word)
	}
	if len(terms) < 3 {
		return ""
	}
	for i, term := range terms[:2] {
		if len(term) > 4 {
			terms[i] = strings.TrimSuffix(term, "s")
		}
	}
	return strings.Join(terms[:2], " ")
}
