package store

import (
	"context"
	"errors"
	"fmt"
)

// WorkerProductPage reads one bounded page of actual Motor product rows.
// Limit is enforced in SQL instead of reading the entire catalog into memory.
// Only the small presentation fields needed by the worker are projected;
// malformed or excessively large legacy JSON is treated as missing data.
type WorkerProductRow struct {
	SKU         string
	Name        string
	Category    string
	Description string
	Active      bool
	Price       int64
}

func (s *Store) WorkerProductPage(ctx context.Context, offset, limit int) ([]WorkerProductRow, error) {
	if offset < 0 || offset > 100000 || limit < 1 || limit > 51 {
		return nil, errors.New("invalid product page")
	}
	// Guard json_type/extract with a CASE; sqlite JSON functions must not
	// inspect malformed legacy rows. Select only an explicit one-unit price.
	rows, err := s.db.QueryContext(ctx, `SELECT sku,active,
  CASE WHEN json_valid(data) THEN substr(CASE WHEN json_type(data,'$.nombre')='text' THEN json_extract(data,'$.nombre') ELSE '' END,1,160) ELSE '' END,
  CASE WHEN json_valid(data) THEN substr(CASE WHEN json_type(data,'$.categoria')='text' THEN json_extract(data,'$.categoria') ELSE '' END,1,120) ELSE '' END,
  CASE WHEN json_valid(data) THEN substr(CASE WHEN json_type(data,'$.descripcion_corta')='text' THEN json_extract(data,'$.descripcion_corta') ELSE '' END,1,600) ELSE '' END,
  COALESCE((SELECT CASE WHEN json_type(o.value,'$.precio')='integer' THEN json_extract(o.value,'$.precio') ELSE 0 END
    FROM json_each(CASE WHEN json_valid(data) THEN CASE WHEN json_type(data,'$.ofertas')='array' THEN json_extract(data,'$.ofertas') ELSE '[]' END ELSE '[]' END) AS o
    WHERE o.type='object' AND json_extract(o.value,'$.unidades')=1
    AND COALESCE(json_extract(o.value,'$.desde'),0)=0 ORDER BY o.key LIMIT 1),0)
  FROM products ORDER BY position,sku LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WorkerProductRow, 0, limit)
	for rows.Next() {
		var row WorkerProductRow
		if err = rows.Scan(&row.SKU, &row.Active, &row.Name, &row.Category, &row.Description, &row.Price); err != nil {
			return nil, err
		}
		if row.Price < 0 {
			row.Price = 0
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// SetWorkerProductActive changes only an existing product's activation flag.
// The catalog revision is bumped atomically, so a local catalog manager sees
// the flag on refresh. This does not edit price, inventory or connections.
func (s *Store) SetWorkerProductActive(ctx context.Context, sku string, active bool) error {
	if sku == "" || len(sku) > 100 {
		return errors.New("invalid product identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE products SET active=?,updated_at=? WHERE sku=?`, boolInt(active), now(), sku)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,rev,updated_at)
 VALUES(?,?,(SELECT COALESCE(MAX(rev),0)+1 FROM settings),?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,rev=excluded.rev,updated_at=excluded.updated_at`,
		catalogRevKey, now().Format("20060102150405.000000000"), now())
	if err != nil {
		return fmt.Errorf("catalog revision: %w", err)
	}
	return tx.Commit()
}
