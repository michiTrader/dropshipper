package store

import (
	"context"
	"database/sql"
	"errors"
)

// A concession belongs to one conversation and one exact product/quantity.
// It is not a coupon that may be stacked on subsequent quotes.
const chatDiscountSchema = `CREATE TABLE IF NOT EXISTS chat_discounts (
	phone TEXT NOT NULL, context_id INTEGER NOT NULL, sku TEXT NOT NULL,
	units INTEGER NOT NULL CHECK(units>0), base_total INTEGER NOT NULL,
	final_total INTEGER NOT NULL CHECK(final_total>0), order_id INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(phone,context_id)
)`

type ChatDiscount struct {
	SKU                  string
	Units                int
	Base, Total, OrderID int64
}

func (s *Store) ChatDiscount(ctx context.Context, phone string) (ChatDiscount, error) {
	var d ChatDiscount
	err := s.db.QueryRowContext(ctx, `SELECT sku,units,base_total,final_total,order_id FROM chat_discounts WHERE phone=? AND context_id=`+contextCutoff, phone, phone).Scan(&d.SKU, &d.Units, &d.Base, &d.Total, &d.OrderID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

func (s *Store) GrantChatDiscount(ctx context.Context, phone string, d ChatDiscount) (ChatDiscount, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO chat_discounts(phone,context_id,sku,units,base_total,final_total,order_id) VALUES(?,`+contextCutoff+`,?,?,?,?,?) ON CONFLICT(phone,context_id) DO NOTHING`, phone, phone, d.SKU, d.Units, d.Base, d.Total, d.OrderID)
	if err != nil {
		return ChatDiscount{}, err
	}
	return s.ChatDiscount(ctx, phone)
}

func (s *Store) BindChatDiscount(ctx context.Context, phone string, d ChatDiscount, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE chat_discounts SET order_id=? WHERE phone=? AND context_id=`+contextCutoff+` AND sku=? AND units=? AND order_id=0`, id, phone, phone, d.SKU, d.Units)
	return err
}
