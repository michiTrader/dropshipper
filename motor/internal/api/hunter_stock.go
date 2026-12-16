package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (s *Server) quoteCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.Candidate
		Dept string `json:"departamento"`
		City string `json:"ciudad"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	in.DropiProductID = strings.TrimSpace(in.DropiProductID)
	quotes, err := s.quoteCandidateRoute(ctx, s.Hub.Dropi(), in.Candidate, in.Dept, in.City)
	if err != nil {
		writeErr(w, err)
		return
	}
	var best dropi.Quote
	for _, q := range quotes {
		if q.Freight > 0 && (best.Freight == 0 || q.Freight < best.Freight) {
			best = q
		}
	}
	if best.Freight == 0 {
		writeErr(w, errors.New("Dropi no devolvió una tarifa válida. Puedes ingresar tu estimado."))
		return
	}
	writeJSON(w, 200, best)
}

func (s *Server) checkCandidateStock(ctx context.Context, client dropi.API, c store.Candidate) error {
	lookup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := client.Product(lookup, c.DropiProductID)
	status, stock := "sin_confirmar", int64(-1)
	var apiErr *dropi.APIError
	if client.Kind() != "mcp" && errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		status = "no_encontrado"
	}
	if err == nil && p.ID == c.DropiProductID && (p.Country == "" || colombia(p.Country)) && p.StockKnown && p.Stock >= 0 {
		status, stock = "confirmado", p.Stock
	}
	return s.Store.RecordCandidateStock(ctx, c, status, stock)
}

func (s *Server) refreshCandidateStock(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	c, err := s.Store.GetCandidate(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	client := s.Hub.Dropi()
	if client == nil || c.DropiProductID == "" || c.Status == store.CandDiscarded {
		writeErr(w, errors.New("el seguimiento requiere conectar Dropi y guardar una ficha activa con ID"))
		return
	}
	if err := s.checkCandidateStock(r.Context(), client, c); err != nil {
		writeErr(w, err)
		return
	}
	c, err = s.Store.GetCandidate(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, s.judge(c))
}

// WatchCandidateStock runs only while the Motor is running and Dropi is connected.
func (s *Server) WatchCandidateStock(ctx context.Context) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		if client := s.Hub.Dropi(); client != nil {
			candidates, err := s.Store.ListCandidates(ctx)
			if err == nil {
				for _, c := range candidates {
					if ctx.Err() != nil {
						return
					}
					if c.DropiProductID != "" && c.Status != store.CandDiscarded {
						if err := s.checkCandidateStock(ctx, client, c); err != nil && s.Log != nil {
							s.Log.Printf("Cazador: no se pudo guardar la consulta de stock de %d: %v", c.ID, err)
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
