package store

import (
	"context"
	"database/sql"
	"errors"
)

const volumeSchema = `CREATE TABLE IF NOT EXISTS order_volume_floor (
	order_id INTEGER PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,
	unit_price INTEGER NOT NULL CHECK(unit_price>=0)
)`

func (s *Store) VolumeFloor(ctx context.Context, id int64) (int64, error) {
	var price int64
	err := s.db.QueryRowContext(ctx, `SELECT unit_price FROM order_volume_floor WHERE order_id=?`, id).Scan(&price)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return price, err
}

func (s *Store) SetVolumeFloor(ctx context.Context, id, price int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO order_volume_floor(order_id,unit_price) VALUES(?,?)
		ON CONFLICT(order_id) DO UPDATE SET unit_price=excluded.unit_price`, id, price)
	return err
}

func (s *Store) DraftCount(ctx context.Context, phone string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM orders WHERE phone=? AND status=? AND `+conversationOrder, phone, OrderDraft, phone).Scan(&count)
	return count, err
}
