package store

import (
	"context"
	"time"
)

type SalesDay struct {
	Date   string `json:"fecha"`
	Orders int    `json:"pedidos"`
	Units  int    `json:"unidades"`
	Total  int64  `json:"total"`
}

const realOrder = `orders.phone NOT LIKE 'sim-%' AND NOT EXISTS (SELECT 1 FROM contacts WHERE phone = orders.phone AND simulated = 1)`

func (s *Store) SalesHistory(ctx context.Context, at time.Time, days int) ([]SalesDay, error) {
	loc := time.FixedZone("COT", -5*3600)
	at = at.In(loc)
	today := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
	start := today.AddDate(0, 0, 1-days)
	series := make([]SalesDay, days)
	dates := make(map[string]int, days)
	for i := range series {
		date := start.AddDate(0, 0, i).Format(time.DateOnly)
		series[i].Date = date
		dates[date] = i
	}
	rows, err := s.db.QueryContext(ctx, `SELECT approved_at, units, total FROM orders
		WHERE approved_at >= ? AND approved_at < ? AND status IN (?,?,?,?) AND `+realOrder, start.UTC(), today.AddDate(0, 0, 1).UTC(),
		OrderApproved, OrderInDropi, OrderInTransit, OrderDelivered)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var approved time.Time
		var units int
		var total int64
		if err := rows.Scan(&approved, &units, &total); err != nil {
			return nil, err
		}
		if i, ok := dates[approved.In(loc).Format(time.DateOnly)]; ok {
			series[i].Orders++
			series[i].Units += units
			series[i].Total += total
		}
	}
	return series, rows.Err()
}
