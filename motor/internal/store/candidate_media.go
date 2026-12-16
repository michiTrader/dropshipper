package store

import (
	"context"
	"database/sql"
	"errors"
)

type CandidateMedia struct {
	ID   int64  `json:"id"`
	Name string `json:"nombre"`
	MIME string `json:"tipo"`
}

func (s *Store) ListCandidateMedia(ctx context.Context, candidate int64) ([]CandidateMedia, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,mime FROM candidate_media WHERE candidate_id=? ORDER BY id", candidate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CandidateMedia{}
	for rows.Next() {
		var item CandidateMedia
		if err := rows.Scan(&item.ID, &item.Name, &item.MIME); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) AddCandidateMedia(ctx context.Context, candidate int64, item CandidateMedia, data []byte) (CandidateMedia, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO candidate_media(candidate_id,name,mime,data)
 SELECT id,?,?,? FROM candidates WHERE id=? AND (SELECT count(*) FROM candidate_media WHERE candidate_id=?) < 12`,
		item.Name, item.MIME, data, candidate, candidate)
	if err != nil {
		return item, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return item, err
	} else if n == 0 {
		return item, errors.New("el producto no existe o ya tiene 12 archivos")
	}
	item.ID, err = result.LastInsertId()
	return item, err
}

func (s *Store) GetCandidateMedia(ctx context.Context, candidate, id int64) (CandidateMedia, []byte, error) {
	var item CandidateMedia
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT id,name,mime,data FROM candidate_media WHERE candidate_id=? AND id=?", candidate, id).Scan(&item.ID, &item.Name, &item.MIME, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return item, data, err
}

func (s *Store) DeleteCandidateMedia(ctx context.Context, candidate, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM candidate_media WHERE candidate_id=? AND id=?", candidate, id)
	return err
}
