package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestQuantityOffersThroughProductAPI(t *testing.T) {
	e := newEnv(t, "")
	p := e.srv.Catalog.Default()
	p.Offers = []catalog.Offer{
		{ID: "x1", Units: 1, Price: 89900},
		{ID: "x2", Units: 2, UnitPrice: 84500},
		{ID: "x3mas", Units: 3, Minimum: true, UnitPrice: 79900},
		{ID: "x5mas", Units: 5, Minimum: true, UnitPrice: 74900},
		{ID: "x6", Units: 6, Price: 430000},
	}
	if r := e.do("PUT", "/api/productos/"+p.SKU, p); r.Code != http.StatusOK {
		t.Fatalf("guardar ofertas: %s", r.Body)
	}
	p, _ = e.srv.Catalog.Get(p.SKU)
	for units, want := range map[int]int64{1: 89900, 2: 169000, 3: 239700, 5: 374500, 6: 430000, 7: 524300} {
		o, ok := p.PriceForQuantity(units)
		if !ok || o.Units != units || o.Price != want {
			t.Errorf("%d unidades: oferta %+v, resultado %v, esperaba %d", units, o, ok, want)
		}
	}
}

func TestResetContextKeepsOldChatAndOrder(t *testing.T) {
	e := newEnv(t, "")
	s := e.srv.Store
	ctx := t.Context()
	const phone = "573001234567"
	if _, err := s.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	old, err := s.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "mensaje anterior"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOrder(ctx, store.Order{Phone: phone, Status: store.OrderDraft}); err != nil {
		t.Fatal(err)
	}
	path := "/api/contactos/" + phone
	if r := e.do("POST", path+"/reiniciar-contexto", map[string]bool{"confirmar": false}); r.Code < 400 {
		t.Fatal("se aceptó un reinicio sin confirmación")
	}
	if r := e.do("POST", path+"/reiniciar-contexto", map[string]bool{"confirmar": true}); r.Code != http.StatusOK {
		t.Fatalf("reinicio: %s", r.Body)
	}
	if _, err := s.PendingReply(ctx, phone); err != store.ErrNotFound {
		t.Fatalf("el mensaje anterior quedó pendiente: %v", err)
	}
	if r := e.do("GET", path+"/mensajes?antes=0", nil); !strings.Contains(r.Body, old.Body) {
		t.Fatalf("el historial desapareció: %s", r.Body)
	}
	if orders, err := s.OrdersFor(ctx, phone); err != nil || len(orders) != 1 {
		t.Fatalf("el pedido anterior desapareció: %v %v", orders, err)
	}
	if orders, err := s.ConversationOrders(ctx, phone); err != nil || len(orders) != 0 {
		t.Fatalf("pedido filtrado en el contexto nuevo: %v %v", orders, err)
	}
	msg, err := s.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "mensaje nuevo"})
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.RecentMessagesThrough(ctx, phone, 10, msg.ID)
	if err != nil || len(history) != 1 || history[0].ID != msg.ID {
		t.Fatalf("historial activo: %v %v", history, err)
	}
}

func TestSalesHistoryExcludesSimulator(t *testing.T) {
	e := newEnv(t, "")
	ctx := t.Context()
	at := time.Now().UTC()
	for _, phone := range []string{"573001234567", "sim-ventas"} {
		if _, err := e.srv.Store.SaveOrder(ctx, store.Order{Phone: phone, Status: store.OrderApproved, Units: 3, Total: 239700, ApprovedAt: &at}); err != nil {
			t.Fatal(err)
		}
	}
	r := e.do("GET", "/api/stats/ventas", nil)
	var days []store.SalesDay
	if err := json.Unmarshal([]byte(r.Body), &days); err != nil || len(days) != 30 || days[29].Orders != 1 || days[29].Total != 239700 {
		t.Fatalf("serie inesperada: %s (%v)", r.Body, err)
	}
}
