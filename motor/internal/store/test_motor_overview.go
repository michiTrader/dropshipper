package store

import "context"

// TestMotorOverview deliberately exposes only aggregate counts. No names,
// identifiers, chat text, settings, credentials, or external operations.
type TestMotorOverview struct {
	Products int64 `json:"productos"`
	Contacts int64 `json:"contactos"`
	Messages int64 `json:"mensajes"`
	Orders   int64 `json:"pedidos"`
}

// ReadTestMotorOverview takes a single SQLite read snapshot.
func (s *Store) ReadTestMotorOverview(ctx context.Context) (TestMotorOverview, error) {
	var result TestMotorOverview
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM products),
		(SELECT count(*) FROM contacts),
		(SELECT count(*) FROM messages),
		(SELECT count(*) FROM orders)`).Scan(&result.Products, &result.Contacts, &result.Messages, &result.Orders)
	return result, err
}
