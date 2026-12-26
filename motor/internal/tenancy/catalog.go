package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrCatalogInvalid = errors.New("datos del catálogo inválidos")
var ErrCatalogForbidden = errors.New("solo el propietario puede modificar el catálogo")

// Money is represented by integer minor units of the item's currency.
// Stock is optional for products and does not apply to services.
type CatalogInput struct {
	Kind        string `json:"tipo"`
	Name        string `json:"nombre"`
	Description string `json:"descripcion"`
	PriceMinor  *int64 `json:"precio_unidades_menores"`
	Stock       *int64 `json:"existencias"`
}
type CatalogItem struct {
	ID          string `json:"id"`
	Kind        string `json:"tipo"`
	Name        string `json:"nombre"`
	Description string `json:"descripcion"`
	PriceMinor  int64  `json:"precio_unidades_menores"`
	Currency    string `json:"moneda"`
	Stock       *int64 `json:"existencias"`
	ArchivedAt  *int64 `json:"archivado_en"`
}

func catalogWorkspace(ctx context.Context, tx *sql.Tx, userID, workspaceID string, write bool) (Workspace, error) {
	var w Workspace
	err := tx.QueryRowContext(ctx, workspaceQuery+" AND w.id=?", userID, workspaceID).Scan(&w.ID, &w.Name, &w.Type, &w.Currency, &w.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, err
	}
	if write && w.Role != "owner" {
		return Workspace{}, ErrCatalogForbidden
	}
	return w, nil
}

func validateCatalog(w Workspace, in CatalogInput) (CatalogInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if !utf8.ValidString(in.Name) || !utf8.ValidString(in.Description) || strings.ContainsRune(in.Name, 0) || strings.ContainsRune(in.Description, 0) ||
		utf8.RuneCountInString(in.Name) < 1 || utf8.RuneCountInString(in.Name) > 120 || utf8.RuneCountInString(in.Description) > 4000 ||
		(in.Kind != "product" && in.Kind != "service") ||
		(w.Type == "products" && in.Kind != "product") || (w.Type == "services" && in.Kind != "service") ||
		in.PriceMinor == nil || *in.PriceMinor < 0 || *in.PriceMinor > 1000000000000 ||
		(in.Stock != nil && (in.Kind == "service" || *in.Stock < 0 || *in.Stock > 1000000000)) {
		return CatalogInput{}, ErrCatalogInvalid
	}
	return in, nil
}

const catalogColumns = "id,kind,name,description,price_minor,currency,stock,archived_at"

type scanner interface{ Scan(...any) error }

func scanCatalog(row scanner) (CatalogItem, error) {
	var i CatalogItem
	err := row.Scan(&i.ID, &i.Kind, &i.Name, &i.Description, &i.PriceMinor, &i.Currency, &i.Stock, &i.ArchivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CatalogItem{}, ErrNotFound
	}
	return i, err
}

func (r *Registry) ListCatalog(ctx context.Context, userID, workspaceID string, limit, offset int) ([]CatalogItem, error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
		return nil, ErrCatalogInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+catalogColumns+" FROM saas_catalog_items WHERE workspace_id=? AND archived_at IS NULL ORDER BY created_at,id LIMIT ? OFFSET ?", workspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CatalogItem{}
	for rows.Next() {
		i, err := scanCatalog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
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

func (r *Registry) GetCatalog(ctx context.Context, userID, workspaceID, itemID string) (CatalogItem, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return CatalogItem{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return CatalogItem{}, err
	}
	i, err := scanCatalog(tx.QueryRowContext(ctx, "SELECT "+catalogColumns+" FROM saas_catalog_items WHERE workspace_id=? AND id=?", workspaceID, itemID))
	if err != nil {
		return CatalogItem{}, err
	}
	return i, tx.Commit()
}

func (r *Registry) SaveCatalog(ctx context.Context, userID, workspaceID, itemID string, in CatalogInput) (CatalogItem, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return CatalogItem{}, err
	}
	defer tx.Rollback()
	w, err := catalogWorkspace(ctx, tx, userID, workspaceID, true)
	if err != nil {
		return CatalogItem{}, err
	}
	in, err = validateCatalog(w, in)
	if err != nil {
		return CatalogItem{}, err
	}
	now := time.Now().Unix()
	if itemID == "" {
		itemID, err = randomSecret()
		if err != nil {
			return CatalogItem{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO saas_catalog_items(workspace_id,id,kind,name,description,price_minor,currency,stock,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, workspaceID, itemID, in.Kind, in.Name, in.Description, *in.PriceMinor, w.Currency, in.Stock, now, now)
	} else {
		old, oldErr := scanCatalog(tx.QueryRowContext(ctx, "SELECT "+catalogColumns+" FROM saas_catalog_items WHERE workspace_id=? AND id=? AND archived_at IS NULL", workspaceID, itemID))
		if oldErr != nil {
			return CatalogItem{}, oldErr
		}
		// Changing the nature or currency of an item would invalidate references
		// from future orders. Archive it and create a new item instead.
		if old.Kind != in.Kind || old.Currency != w.Currency {
			return CatalogItem{}, ErrCatalogInvalid
		}
		_, err = tx.ExecContext(ctx, `UPDATE saas_catalog_items SET name=?,description=?,price_minor=?,stock=?,updated_at=? WHERE workspace_id=? AND id=? AND archived_at IS NULL`, in.Name, in.Description, *in.PriceMinor, in.Stock, now, workspaceID, itemID)
	}
	if err != nil {
		return CatalogItem{}, err
	}
	i, err := scanCatalog(tx.QueryRowContext(ctx, "SELECT "+catalogColumns+" FROM saas_catalog_items WHERE workspace_id=? AND id=?", workspaceID, itemID))
	if err != nil {
		return CatalogItem{}, err
	}
	return i, tx.Commit()
}

func (r *Registry) ArchiveCatalog(ctx context.Context, userID, workspaceID, itemID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE saas_catalog_items SET archived_at=COALESCE(archived_at,?),updated_at=CASE WHEN archived_at IS NULL THEN ? ELSE updated_at END WHERE workspace_id=? AND id=?`, time.Now().Unix(), time.Now().Unix(), workspaceID, itemID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
