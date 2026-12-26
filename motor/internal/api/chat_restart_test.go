package api

import (
	"net/http"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// A full restart wipes the conversation: messages, notes, chat alerts and any
// order that never left. A real order stays.
func TestRestartChatDeletesEverything(t *testing.T) {
	e := newEnv(t, "")
	s := e.srv.Store
	ctx := t.Context()
	const phone = "573001234567"
	if _, err := s.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNotes(ctx, phone, "prefiere contraentrega"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "hola"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOrder(ctx, store.Order{Phone: phone, Status: store.OrderDraft, Address: "Calle 1 # 2-3"}); err != nil {
		t.Fatal(err)
	}
	real, err := s.SaveOrder(ctx, store.Order{Phone: phone, Status: store.OrderApproved, Total: 89900})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAlert(ctx, store.Alert{Phone: phone, Kind: store.AlertInfo, Message: "aviso del chat"}); err != nil {
		t.Fatal(err)
	}
	path := "/api/contactos/" + phone
	if r := e.do("POST", path+"/reiniciar-chat", map[string]bool{"confirmar": false}); r.Code < 400 {
		t.Fatal("se aceptó un reinicio sin confirmación")
	}
	if r := e.do("POST", path+"/reiniciar-chat", map[string]bool{"confirmar": true}); r.Code != http.StatusOK {
		t.Fatalf("reinicio: %s", r.Body)
	}
	if ms, err := s.Messages(ctx, phone, 0, 0); err != nil || len(ms) != 0 {
		t.Fatalf("quedaron mensajes: %v %v", ms, err)
	}
	orders, err := s.OrdersFor(ctx, phone)
	if err != nil || len(orders) != 1 || orders[0].ID != real.ID {
		t.Fatalf("solo debía quedar el pedido real: %+v %v", orders, err)
	}
	if c, err := s.GetContact(ctx, phone); err != nil || c.Notes != "" {
		t.Fatalf("las notas debieron borrarse: %+v %v", c, err)
	}
	alerts, err := s.OpenAlerts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range alerts {
		if a.Phone == phone {
			t.Fatalf("quedó un aviso del chat: %+v", a)
		}
	}
	if _, err := s.PendingReply(ctx, phone); err != store.ErrNotFound {
		t.Fatalf("quedó una respuesta pendiente: %v", err)
	}
}