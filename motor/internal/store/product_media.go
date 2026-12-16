package store

import (
	"context"
	"database/sql"
	"errors"
)

const productMediaSchema = `CREATE TABLE IF NOT EXISTS product_media (
	id INTEGER PRIMARY KEY AUTOINCREMENT, sku TEXT NOT NULL,
	name TEXT NOT NULL, mime TEXT NOT NULL, description TEXT NOT NULL,
	active INTEGER NOT NULL, data BLOB NOT NULL
)`

type ProductMedia struct {
	ID          int64  `json:"id"`
	Name        string `json:"nombre"`
	MIME        string `json:"tipo"`
	Description string `json:"descripcion"`
	Active      bool   `json:"activo"`
}

func (s *Store) ProductMediaList(ctx context.Context, sku string) ([]ProductMedia, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,mime,description,active FROM product_media WHERE sku=? ORDER BY id`, sku)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ProductMedia{}
	for rows.Next() {
		var m ProductMedia
		if err := rows.Scan(&m.ID, &m.Name, &m.MIME, &m.Description, &m.Active); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// CandidateProductImage uses only a candidate linked to this exact product
// or the exact Dropi reference. Never guess a picture by name similarity.
func (s *Store) CandidateProductImage(ctx context.Context, sku, dropiID string) (string, error) {
	var image string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(research,'$.imagen') FROM candidates
		WHERE ((product_sku=? AND (?='' OR dropi_product_id=?)) OR (?<>'' AND dropi_product_id=?)) AND research<>''
		AND json_extract(research,'$.imagen')<>'' ORDER BY CASE WHEN product_sku=? THEN 0 ELSE 1 END,id DESC LIMIT 1`, sku, dropiID, dropiID, dropiID, dropiID, sku).Scan(&image)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return image, err
}

func (s *Store) AddProductMedia(ctx context.Context, sku string, m ProductMedia, data []byte) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO product_media(sku,name,mime,description,active,data)
		SELECT sku,?,?,?,?,? FROM products WHERE sku=? AND (SELECT count(*) FROM product_media WHERE sku=?)<12`, m.Name, m.MIME, m.Description, m.Active, data, sku, sku)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("producto inexistente o máximo de 12 materiales alcanzado")
	}
	return err
}

func (s *Store) ReadProductMedia(ctx context.Context, sku string, id int64) (ProductMedia, []byte, error) {
	m := ProductMedia{ID: id}
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT name,mime,description,active,data FROM product_media WHERE sku=? AND id=?`, sku, id).Scan(&m.Name, &m.MIME, &m.Description, &m.Active, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return m, data, err
}

func (s *Store) EditProductMedia(ctx context.Context, sku string, id int64, description string, active bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE product_media SET description=?,active=? WHERE sku=? AND id=?`, description, active, sku, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DescribeProductPhoto(ctx context.Context, sku string, id int64, description string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE product_media SET description=? WHERE sku=? AND id=? AND description='' AND mime LIKE 'image/%'`, description, sku, id)
	return err
}
