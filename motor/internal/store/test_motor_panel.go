package store

import "context"

// TestMotorPanel is a bounded, read-only snapshot of synthetic state. It is
// deliberately not a legacy API proxy. Contact IDs are local to this snapshot;
// no phone numbers, addresses, credentials, payment fields or media paths.
type TestMotorPanel struct {
	Overview TestMotorOverview  `json:"resumen"`
	Products []TestPanelProduct `json:"productos"`
	Contacts []TestPanelContact `json:"contactos"`
	Messages []TestPanelMessage `json:"mensajes"`
	Orders   []TestPanelOrder   `json:"pedidos"`
}
type TestPanelProduct struct {
	SKU    string `json:"sku"`
	Name   string `json:"nombre"`
	Active bool   `json:"activo"`
}
type TestPanelContact struct {
	ID    int    `json:"id"`
	Name  string `json:"nombre"`
	Stage string `json:"estado"`
}
type TestPanelMessage struct {
	Contact   int    `json:"contacto"`
	Direction string `json:"direccion"`
	Text      string `json:"texto"`
}
type TestPanelOrder struct {
	ID      int64  `json:"id"`
	Product string `json:"producto"`
	Status  string `json:"estado"`
	Units   int64  `json:"unidades"`
}

// ReadTestMotorPanel is for the dedicated synthetic worker only. One read
// transaction makes the contact references and overview counters consistent.
func (s *Store) ReadTestMotorPanel(ctx context.Context) (TestMotorPanel, error) {
	v := TestMotorPanel{Products: []TestPanelProduct{}, Contacts: []TestPanelContact{}, Messages: []TestPanelMessage{}, Orders: []TestPanelOrder{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM products),
		(SELECT count(*) FROM contacts WHERE simulated=1),
		(SELECT count(*) FROM messages m JOIN contacts c ON c.phone=m.phone WHERE c.simulated=1),
		(SELECT count(*) FROM orders o JOIN contacts c ON c.phone=o.phone WHERE c.simulated=1)`).Scan(&v.Overview.Products, &v.Overview.Contacts, &v.Overview.Messages, &v.Overview.Orders); err != nil {
		return v, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT substr(sku,1,100),
		substr(CASE WHEN json_valid(data) THEN CASE WHEN json_type(data,'$.nombre')='text' THEN json_extract(data,'$.nombre') ELSE '' END ELSE '' END,1,160),active
		FROM products ORDER BY position,sku LIMIT 50`)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var p TestPanelProduct
		if err = rows.Scan(&p.SKU, &p.Name, &p.Active); err != nil {
			rows.Close()
			return v, err
		}
		v.Products = append(v.Products, p)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return v, err
	}
	rows.Close()
	refs := map[string]int{}
	rows, err = tx.QueryContext(ctx, `SELECT phone,substr(name,1,120),substr(stage,1,40)
		FROM contacts WHERE simulated=1 ORDER BY last_message_at DESC,phone LIMIT 50`)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var c TestPanelContact
		var phone string
		if err = rows.Scan(&phone, &c.Name, &c.Stage); err != nil {
			rows.Close()
			return v, err
		}
		c.ID = len(v.Contacts) + 1
		refs[phone] = c.ID
		v.Contacts = append(v.Contacts, c)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return v, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT m.phone,substr(m.direction,1,10),CASE WHEN m.kind='text' THEN substr(m.body,1,500) ELSE '[Archivo no incluido]' END
		FROM messages m JOIN contacts c ON c.phone=m.phone WHERE c.simulated=1 ORDER BY m.id DESC LIMIT 100`)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var m TestPanelMessage
		var phone string
		if err = rows.Scan(&phone, &m.Direction, &m.Text); err != nil {
			rows.Close()
			return v, err
		}
		if id, ok := refs[phone]; ok {
			m.Contact = id
			v.Messages = append(v.Messages, m)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return v, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT o.id,substr(o.product_name,1,160),substr(o.status,1,40),o.units
		FROM orders o JOIN contacts c ON c.phone=o.phone WHERE c.simulated=1 ORDER BY o.id DESC LIMIT 50`)
	if err != nil {
		return v, err
	}
	for rows.Next() {
		var o TestPanelOrder
		if err = rows.Scan(&o.ID, &o.Product, &o.Status, &o.Units); err != nil {
			rows.Close()
			return v, err
		}
		v.Orders = append(v.Orders, o)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return v, err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return v, err
	}
	return v, nil
}
