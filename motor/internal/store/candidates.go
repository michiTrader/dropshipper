package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Candidate statuses.
const (
	CandNew       = "nuevo"
	CandTesting   = "probando"
	CandDiscarded = "descartado"
	CandConverted = "convertido"
)

// Candidate is a product the owner is considering selling. The numbers come
// from what the owner sees in Dropi and in DropKiller; -1 means "not known".
type Candidate struct {
	ID             int64              `json:"id"`
	Name           string             `json:"nombre"`
	DropiProductID string             `json:"dropi_product_id"`
	Source         string             `json:"fuente"`
	Cost           int64              `json:"costo"`
	SalePrice      int64              `json:"precio_venta"`
	Freight        int64              `json:"flete"`
	Stock          int64              `json:"stock"`
	Sales7d        int                `json:"ventas_7d"`
	ActiveAds      *int               `json:"anuncios_activos"`
	Advertisers    int                `json:"anunciantes"`
	Link           string             `json:"enlace"`
	Notes          string             `json:"notas"`
	Status         string             `json:"estado"`
	ProductSKU     string             `json:"producto_sku"`
	CreatedAt      time.Time          `json:"creado"`
	UpdatedAt      time.Time          `json:"actualizado"`
	Research       *CandidateResearch `json:"investigacion,omitempty"`
	HasLanding     bool               `json:"tiene_landing,omitempty"`
	StockCheckedAt string             `json:"stock_consultado,omitempty"`
	StockCheck     string             `json:"consulta_stock,omitempty"`
}

// CandidateResearch is the evidence captured when a catalog result was saved.
type CandidateResearch struct {
	Key            string `json:"clave"`
	DropkillerID   string `json:"dropkiller_id,omitempty"`
	DropkillerURL  string `json:"enlace_dropkiller,omitempty"`
	Image          string `json:"imagen,omitempty"`
	Supplier       string `json:"proveedor,omitempty"`
	Description    string `json:"descripcion,omitempty"`
	Sales30d       *int64 `json:"ventas_30d,omitempty"`
	TotalSales     *int64 `json:"ventas_acumuladas,omitempty"`
	AdViews        *int64 `json:"vistas_anuncio,omitempty"`
	ObservedAds    *int64 `json:"anuncios_observados,omitempty"`
	ActiveAdSince  string `json:"anuncio_activo_desde,omitempty"`
	Advertiser     string `json:"anunciante_observado,omitempty"`
	AdText         string `json:"texto_anuncio,omitempty"`
	DropiVerified  bool   `json:"ficha_dropi,omitempty"`
	AssumedCPA     *int64 `json:"cpa_simulado,omitempty"`
	ExpectedProfit *int64 `json:"ganancia_estimada,omitempty"`
	Assessment     string `json:"evaluacion,omitempty"`
	ScopePending   bool   `json:"por_confirmar,omitempty"`
	FreightCity    string `json:"flete_referencia,omitempty"`
	Score          int    `json:"puntaje"`
	Analysis       string `json:"analisis,omitempty"`
	TargetCPA      *int64 `json:"cpa_referencia,omitempty"`
}

const candCols = `id, name, dropi_product_id, source, cost, sale_price, freight, stock, sales7d, advertisers, active_ads, link, notes, status, product_sku, created_at, updated_at, research, landing_html <> '', stock_checked_at, stock_check`

func (s *Store) CandidateProductDescription(ctx context.Context, sku, dropiID string) (string, error) {
	var description string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(research,'$.descripcion') FROM candidates
		WHERE product_sku=? AND dropi_product_id=? AND research<>''
		AND json_extract(research,'$.ficha_dropi')=1 AND json_extract(research,'$.descripcion')<>''
		ORDER BY id DESC LIMIT 1`, sku, dropiID).Scan(&description)
	return description, err
}

func scanCandidate(row interface{ Scan(...any) error }) (Candidate, error) {
	var c Candidate
	var research string
	err := row.Scan(&c.ID, &c.Name, &c.DropiProductID, &c.Source, &c.Cost, &c.SalePrice, &c.Freight, &c.Stock,
		&c.Sales7d, &c.Advertisers, &c.ActiveAds, &c.Link, &c.Notes, &c.Status, &c.ProductSKU, &c.CreatedAt, &c.UpdatedAt, &research, &c.HasLanding, &c.StockCheckedAt, &c.StockCheck)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err == nil && research != "" {
		err = json.Unmarshal([]byte(research), &c.Research)
	}
	return c, err
}

func normCandidate(c *Candidate) {
	c.Name = truncate(strings.TrimSpace(c.Name), 200)
	c.DropiProductID = truncate(strings.TrimSpace(c.DropiProductID), 60)
	c.Source = truncate(strings.TrimSpace(c.Source), 40)
	c.Link = truncate(strings.TrimSpace(c.Link), 500)
	c.Notes = truncate(strings.TrimSpace(c.Notes), 2000)
	if c.Stock < -1 {
		c.Stock = -1
	}
	if c.Sales7d < -1 {
		c.Sales7d = -1
	}
	if c.Advertisers < -1 {
		c.Advertisers = -1
	}
	if c.Cost < 0 {
		c.Cost = 0
	}
	if c.SalePrice < 0 {
		c.SalePrice = 0
	}
	if c.Freight < 0 {
		c.Freight = 0
	}
	switch c.Status {
	case CandNew, CandTesting, CandDiscarded, CandConverted:
	default:
		c.Status = CandNew
	}
}

// SaveCandidate inserts (ID 0) or updates a candidate.
func (s *Store) SaveCandidate(ctx context.Context, c Candidate) (Candidate, error) {
	normCandidate(&c)
	if c.Name == "" {
		return c, errors.New("ponle un nombre al producto")
	}
	t := now()
	if c.ID == 0 {
		c.CreatedAt, c.UpdatedAt = t, t
		var key, research string
		if c.Research != nil {
			key = truncate(strings.TrimSpace(c.Research.Key), 240)
			raw, err := json.Marshal(c.Research)
			if err != nil {
				return c, err
			}
			research = string(raw)
		}
		res, err := s.db.ExecContext(ctx, `INSERT INTO candidates(name, dropi_product_id, source, cost, sale_price, freight, stock, sales7d, advertisers, active_ads, link, notes, status, product_sku, created_at, updated_at, research_key, research)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(research_key) WHERE research_key <> '' DO NOTHING`,
			c.Name, c.DropiProductID, c.Source, c.Cost, c.SalePrice, c.Freight, c.Stock, c.Sales7d, c.Advertisers, c.ActiveAds, c.Link, c.Notes, c.Status, c.ProductSKU, c.CreatedAt, c.UpdatedAt, key, research)
		if err != nil {
			return c, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return scanCandidate(s.db.QueryRowContext(ctx, `SELECT `+candCols+` FROM candidates WHERE research_key=?`, key))
		}
		c.ID, _ = res.LastInsertId()
		return c, nil
	}
	c.UpdatedAt = t
	res, err := s.db.ExecContext(ctx, `UPDATE candidates SET name=?, source=?, cost=?, sale_price=?, freight=?,
		stock=CASE WHEN dropi_product_id=? AND stock_checked_at<>'' THEN stock ELSE ? END,
		stock_check=CASE WHEN dropi_product_id=? THEN stock_check ELSE '' END,
		stock_checked_at=CASE WHEN dropi_product_id=? THEN stock_checked_at ELSE '' END,
		dropi_product_id=?, sales7d=?, advertisers=?, active_ads=?, link=?, notes=?, status=?, product_sku=?, updated_at=? WHERE id=?`,
		c.Name, c.Source, c.Cost, c.SalePrice, c.Freight, c.DropiProductID, c.Stock, c.DropiProductID, c.DropiProductID,
		c.DropiProductID, c.Sales7d, c.Advertisers, c.ActiveAds, c.Link, c.Notes, c.Status, c.ProductSKU, c.UpdatedAt, c.ID)
	if err != nil {
		return c, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, ErrNotFound
	}
	return s.GetCandidate(ctx, c.ID)
}

// RecordCandidateStock preserves the last known count on incomplete responses.
func (s *Store) RecordCandidateStock(ctx context.Context, c Candidate, status string, stock int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := now()
	if status == "confirmado" && stock > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO alerts(phone,order_id,kind,message,created_at)
			SELECT '',0,'stock_repuesto',name || ' volvió a tener stock en Dropi (' || ? || ' unidades).',?
			FROM candidates WHERE id=? AND dropi_product_id=? AND status<>'descartado' AND stock=0`, stock, t, c.ID, c.DropiProductID)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE candidates SET stock=CASE WHEN ?='confirmado' THEN ? ELSE stock END,
		stock_check=?, stock_checked_at=? WHERE id=? AND dropi_product_id=? AND status<>'descartado'`, status, stock, status, t.Format(time.RFC3339), c.ID, c.DropiProductID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SaveCandidateLanding(ctx context.Context, id int64, content, options string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE candidates SET landing_html=?, landing_options=?, updated_at=? WHERE id=?`, content, options, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CandidateLanding(ctx context.Context, id int64) (string, string, error) {
	var content, options string
	err := s.db.QueryRowContext(ctx, `SELECT landing_html, landing_options FROM candidates WHERE id=?`, id).Scan(&content, &options)
	if errors.Is(err, sql.ErrNoRows) || err == nil && content == "" {
		return "", "", ErrNotFound
	}
	return content, options, err
}

func (s *Store) LandingCandidateBySKU(ctx context.Context, sku string) (int64, error) {
	if sku == "" {
		return 0, nil
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM candidates WHERE product_sku=? AND landing_html <> '' ORDER BY updated_at DESC, id DESC LIMIT 1`, sku).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// GetCandidate reads one candidate.
func (s *Store) GetCandidate(ctx context.Context, id int64) (Candidate, error) {
	return scanCandidate(s.db.QueryRowContext(ctx, `SELECT `+candCols+` FROM candidates WHERE id = ?`, id))
}

// ListCandidates returns every candidate, newest first.
func (s *Store) ListCandidates(ctx context.Context) ([]Candidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+candCols+` FROM candidates ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteCandidate removes a candidate (the product created from it, if any, stays).
func (s *Store) DeleteCandidate(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM candidates WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
