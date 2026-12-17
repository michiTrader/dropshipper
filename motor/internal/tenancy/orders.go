package tenancy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type DraftLineInput struct {
	ItemID   string `json:"articulo_id"`
	Quantity int64  `json:"cantidad"`
}
type DraftOrderInput struct {
	RequestKey string           `json:"solicitud_id"`
	CustomerID string           `json:"cliente_id"`
	Lines      []DraftLineInput `json:"articulos"`
}
type OrderLine struct {
	ItemID         string `json:"articulo_id"`
	Name           string `json:"nombre"`
	Kind           string `json:"tipo"`
	Quantity       int64  `json:"cantidad"`
	UnitPriceMinor int64  `json:"precio_unitario_unidades_menores"`
}
type DraftOrder struct {
	ID           string `json:"id"`
	CustomerID   string `json:"cliente_id"`
	CustomerName string `json:"cliente_nombre"`
	Status       string `json:"estado"`
	Currency     string `json:"moneda"`
	TotalMinor   int64  `json:"total_unidades_menores"`
	CreatedAt    int64  `json:"creado_en"`
}
type DraftOrderDetail struct {
	DraftOrder
	Lines []OrderLine `json:"articulos"`
}

const orderColumns = "id,customer_id,(SELECT name FROM saas_customers c WHERE c.workspace_id=saas_orders.workspace_id AND c.id=saas_orders.customer_id),status,currency,total_minor,created_at"
const maxDraftTotal int64 = 1000000000000000

var ErrDraftConflict = errors.New("la solicitud ya se utilizó con otros datos")

func scanOrder(row scanner) (DraftOrder, error) {
	var o DraftOrder
	err := row.Scan(&o.ID, &o.CustomerID, &o.CustomerName, &o.Status, &o.Currency, &o.TotalMinor, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DraftOrder{}, ErrNotFound
	}
	return o, err
}

// CreateDraftOrder saves a local draft only. The total and price snapshots are
// computed from the active catalog; no stock reservation, payment, approval,
// WhatsApp message or external order is triggered by this method.
func (r *Registry) CreateDraftOrder(ctx context.Context, userID, workspaceID string, in DraftOrderInput) (DraftOrderDetail, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	defer tx.Rollback()
	w, err := catalogWorkspace(ctx, tx, userID, workspaceID, true)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	if len(in.Lines) < 1 || len(in.Lines) > 50 || in.CustomerID == "" || len(in.RequestKey) < 16 || len(in.RequestKey) > 128 || strings.IndexFunc(in.RequestKey, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_')
	}) >= 0 {
		return DraftOrderDetail{}, ErrOperationInvalid
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	requestHash := digest(string(raw))
	var existingID, existingHash string
	err = tx.QueryRowContext(ctx, "SELECT id,request_hash FROM saas_orders WHERE workspace_id=? AND request_key=?", workspaceID, in.RequestKey).Scan(&existingID, &existingHash)
	if err == nil {
		if existingHash != requestHash {
			return DraftOrderDetail{}, ErrDraftConflict
		}
		old, e := getDraftDetail(ctx, tx, workspaceID, existingID)
		if e != nil {
			return DraftOrderDetail{}, e
		}
		if e = tx.Commit(); e != nil {
			return DraftOrderDetail{}, e
		}
		return old, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return DraftOrderDetail{}, err
	}
	customer, err := scanCustomer(tx.QueryRowContext(ctx, "SELECT "+customerColumns+" FROM saas_customers WHERE workspace_id=? AND id=? AND archived_at IS NULL", workspaceID, in.CustomerID))
	if err != nil {
		return DraftOrderDetail{}, err
	}
	id, err := randomSecret()
	if err != nil {
		return DraftOrderDetail{}, err
	}
	o := DraftOrderDetail{DraftOrder: DraftOrder{ID: id, CustomerID: in.CustomerID, CustomerName: customer.Name, Status: "draft", Currency: w.Currency, CreatedAt: time.Now().Unix()}, Lines: []OrderLine{}}
	seen := map[string]bool{}
	for _, l := range in.Lines {
		if l.ItemID == "" || seen[l.ItemID] || l.Quantity < 1 || l.Quantity > 1000 {
			return DraftOrderDetail{}, ErrOperationInvalid
		}
		seen[l.ItemID] = true
		i, err := scanCatalog(tx.QueryRowContext(ctx, "SELECT "+catalogColumns+" FROM saas_catalog_items WHERE workspace_id=? AND id=? AND archived_at IS NULL", workspaceID, l.ItemID))
		if err != nil {
			return DraftOrderDetail{}, err
		}
		if i.Currency != w.Currency {
			return DraftOrderDetail{}, ErrOperationInvalid
		}
		if i.PriceMinor < 0 || i.PriceMinor > (maxDraftTotal-o.TotalMinor)/l.Quantity {
			return DraftOrderDetail{}, ErrOperationInvalid
		}
		o.TotalMinor += i.PriceMinor * l.Quantity
		o.Lines = append(o.Lines, OrderLine{ItemID: i.ID, Name: i.Name, Kind: i.Kind, Quantity: l.Quantity, UnitPriceMinor: i.PriceMinor})
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO saas_orders(workspace_id,id,customer_id,request_key,request_hash,status,currency,total_minor,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, workspaceID, o.ID, o.CustomerID, in.RequestKey, requestHash, o.Status, o.Currency, o.TotalMinor, o.CreatedAt); err != nil {
		return DraftOrderDetail{}, err
	}
	for n, l := range o.Lines {
		if _, err = tx.ExecContext(ctx, `INSERT INTO saas_order_lines(workspace_id,order_id,position,item_id,item_name,item_kind,quantity,unit_price_minor) VALUES(?,?,?,?,?,?,?,?)`, workspaceID, o.ID, n, l.ItemID, l.Name, l.Kind, l.Quantity, l.UnitPriceMinor); err != nil {
			return DraftOrderDetail{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return DraftOrderDetail{}, err
	}
	return o, nil
}
func (r *Registry) ListDraftOrders(ctx context.Context, userID, workspaceID string, limit, offset int) ([]DraftOrder, error) {
	if !validPage(limit, offset) {
		return nil, ErrOperationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+orderColumns+" FROM saas_orders WHERE workspace_id=? ORDER BY created_at DESC,id LIMIT ? OFFSET ?", workspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DraftOrder{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
func (r *Registry) GetDraftOrder(ctx context.Context, userID, workspaceID, id string) (DraftOrderDetail, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return DraftOrderDetail{}, err
	}
	out, err := getDraftDetail(ctx, tx, workspaceID, id)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	if err = tx.Commit(); err != nil {
		return DraftOrderDetail{}, err
	}
	return out, nil
}
func getDraftDetail(ctx context.Context, tx *sql.Tx, workspaceID, id string) (DraftOrderDetail, error) {
	o, err := scanOrder(tx.QueryRowContext(ctx, "SELECT "+orderColumns+" FROM saas_orders WHERE workspace_id=? AND id=?", workspaceID, id))
	if err != nil {
		return DraftOrderDetail{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT item_id,item_name,item_kind,quantity,unit_price_minor FROM saas_order_lines WHERE workspace_id=? AND order_id=? ORDER BY position`, workspaceID, id)
	if err != nil {
		return DraftOrderDetail{}, err
	}
	defer rows.Close()
	out := DraftOrderDetail{DraftOrder: o, Lines: []OrderLine{}}
	for rows.Next() {
		var l OrderLine
		if err = rows.Scan(&l.ItemID, &l.Name, &l.Kind, &l.Quantity, &l.UnitPriceMinor); err != nil {
			return DraftOrderDetail{}, err
		}
		out.Lines = append(out.Lines, l)
	}
	if err = rows.Err(); err != nil {
		return DraftOrderDetail{}, err
	}
	rows.Close()
	return out, nil
}
