package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/sales"
	"github.com/michiTrader/dropshipper/motor/internal/settings"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// dropiOrdersFake is a Dropi that also accepts orders and counts them.
type dropiOrdersFake struct {
	mu      sync.Mutex
	created int
	last    map[string]any
	failing bool
}

func (f *dropiOrdersFake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.created }

func newDropiOrdersFake(t *testing.T, token string) *dropiOrdersFake {
	t.Helper()
	f := &dropiOrdersFake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("dropi-integration-key") != token {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"Access denied"}`))
			return
		}
		switch r.URL.Path {
		case "/department":
			_, _ = w.Write([]byte(`{"isSuccess":true,"objects":[{"id":1,"name":"Antioquia"}]}`))
		case "/orders/cotizaEnvioTransportadoraV2":
			_, _ = w.Write([]byte(`{"isSuccess":true,"objects":[
				{"distribution_company":{"name":"COORDINADORA"},"shipping_amount":19000,"delivery_days":2},
				{"distribution_company":{"name":"ENVIA"},"shipping_amount":14000,"delivery_days":5}]}`))
		case "/products/v2/77":
			_, _ = w.Write([]byte(`{"isSuccess":true,"objects":{"id":77,"name":"Masajeador","sale_price":26000,"stock":42}}`))
		case "/orders/myorders":
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.failing {
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"isSuccess":false,"message":"boom"}`))
				return
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &f.last)
			f.created++
			_, _ = w.Write([]byte(`{"isSuccess":true,"objects":{"id":9912,"distribution_company":{"name":"ENVIA"}}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	old := dropi.BaseURLOverride
	dropi.BaseURLOverride = srv.URL
	t.Cleanup(func() { dropi.BaseURLOverride = old })
	return f
}

// pendingOrder saves a complete order waiting for approval and returns its id.
func pendingOrder(t *testing.T, e *env, status string, dropiProductID string) int64 {
	t.Helper()
	p := e.cat.Default()
	p.DropiProductID = dropiProductID
	if _, err := e.cat.Save(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	of := p.Offers[0]
	o, err := e.srv.Store.SaveOrder(t.Context(), store.Order{
		Phone: "573001112233", Status: status, ProductSKU: p.SKU, ProductName: p.Name,
		OfferID: of.ID, OfferLabel: of.Label, Units: of.Units, Total: of.Price,
		CustomerName: "Ana María Pérez Gómez", Email: "ana@example.com", CustomerPhone: "3001112233",
		Department: "Antioquia", City: "Medellín", Neighborhood: "Laureles", Address: "Calle 10 # 20-30",
		Carrier: "Envía", CODAmount: of.Price, PaymentPolicy: "contraentrega",
	})
	if err != nil {
		t.Fatal(err)
	}
	return o.ID
}

func orderURL(id int64, action string) string {
	return "/api/pedidos/" + strconv.FormatInt(id, 10) + "/" + action
}

type orderTransport func(*http.Request) (*http.Response, error)

func (f orderTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAutomaticApprovalHandoffAndShipmentStatus(t *testing.T) {
	for _, mode := range []string{"real", "simulador", "error de Dropi", "fuera de las reglas", "cancelado durante la espera", "piloto manual"} {
		t.Run(mode, func(t *testing.T) {
			e := newEnv(t, "")
			err := e.set.Update(t.Context(), func(st *settings.Settings) error {
				st.Negocio.Autonomia.AutoAprobarPedidos = true
				// This test exercises the configured 10-minute retract window, not the valid immediate mode.
				st.Negocio.Autonomia.AutoEsperaMinutos = 10
				st.Negocio.Autonomia.AutoSoloRiesgoBajo = true
				st.Negocio.Dropi.Modo = "api"
				st.Dropi.Token = "tok-dropi-pruebas"
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			client := e.srv.Hub.Dropi().(*dropi.Client)
			calls := 0
			client.HTTP.Transport = orderTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.Path != "/integrations/orders/myorders" {
					t.Fatalf("solicitud inesperada: %s %s", r.Method, r.URL.Path)
				}
				calls++
				if mode == "error de Dropi" {
					return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("servicio no disponible"))}, nil
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"isSuccess":true,"objects":{"id":9912}}`))}, nil
			})
			e.srv.Sales.AfterAutoApproval = e.srv.ShipAutoApproved
			if mode == "piloto manual" {
				e.srv.Sales.ManualOnly = true
				e.srv.Engine.ManualOnly = true
			}
			now := time.Now().UTC()
			e.srv.Sales.Now = func() time.Time { return now }
			id := pendingOrder(t, e, store.OrderDraft, "555")
			p := e.cat.Default()
			p.CostConfirmed = true
			if _, err := e.cat.Save(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			order, err := e.srv.Store.GetOrder(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			order.Risk = "normal"
			if mode == "simulador" {
				order.Phone = "sim-envio"
			}
			if mode == "fuera de las reglas" {
				order.Risk = "lejano"
			}
			if _, err = e.srv.Store.SaveOrder(t.Context(), order); err != nil {
				t.Fatal(err)
			}

			result, err := e.srv.Sales.Confirm(t.Context(), order.Phone)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != store.OrderPendingApprove || calls != 0 {
				t.Fatalf("confirmar no debe crear una orden de inmediato: %s, %d llamadas", result.Status, calls)
			}
			now = now.Add(9 * time.Minute)
			e.srv.Sales.ProcessAutoApprovals(t.Context())
			if calls != 0 {
				t.Fatal("la orden se creó antes de cumplirse los diez minutos")
			}
			if mode == "cancelado durante la espera" {
				if _, err := e.srv.Sales.CancelOrder(t.Context(), order.Phone, id, "el cliente se retractó", "ia"); err != nil {
					t.Fatal(err)
				}
			}
			now = now.Add(time.Minute)
			e.srv.Sales.ProcessAutoApprovals(t.Context())
			saved, err := e.srv.Store.GetOrder(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "real" {
				if retry := e.srv.ShipAutoApproved(t.Context(), order); retry.DropiOrderID != "9912" {
					t.Fatalf("no se recuperó la orden ya creada: %+v", retry)
				}
			}
			last := e.do("GET", "/api/pedidos/ultimo-envio", nil)
			if last.Code != 200 {
				t.Fatalf("estado de envío: %d %s", last.Code, last.Body)
			}
			want := map[string]string{"real": store.OrderInDropi, "simulador": store.OrderApproved, "error de Dropi": store.OrderApproved, "fuera de las reglas": store.OrderPendingApprove, "cancelado durante la espera": store.OrderCancelled, "piloto manual": store.OrderPendingApprove}
			wantCalls := 0
			if mode == "real" || mode == "error de Dropi" {
				wantCalls = 1
			}
			if saved.Status != want[mode] || calls != wantCalls {
				t.Fatalf("estado=%s, llamadas a Dropi=%d; esperado %s, %d", saved.Status, calls, want[mode], wantCalls)
			}
			shipment := last.json(t)
			if mode == "simulador" {
				if shipment["id"] != float64(0) {
					t.Fatalf("la prueba no debe aparecer en el panel: %s", last.Body)
				}
			} else if shipment["id"] != float64(id) || shipment["status"] != want[mode] ||
				shipment["requiere_revision"] != (mode == "error de Dropi") {
				t.Fatalf("estado del panel: %s", last.Body)
			}
		})
	}
}

func TestCancellationUsesDropiStatusWithoutAssumingSuccess(t *testing.T) {
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-pruebas")
	e.srv.Sales.Dropi = e.srv.Hub.Dropi
	ctx := t.Context()
	id := pendingOrder(t, e, store.OrderInDropi, "555")
	o, err := e.srv.Store.GetOrder(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	o.DropiOrderID = "9912"
	if _, err := e.srv.Store.SaveOrder(ctx, o); err != nil {
		t.Fatal(err)
	}
	status := "PENDIENTE"
	client := e.srv.Hub.Dropi().(*dropi.Client)
	client.HTTP.Transport = orderTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/orders/myorders/9912") {
			t.Fatalf("solicitud inesperada: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			`{"isSuccess":true,"objects":{"id":9912,"status":"` + status + `"}}`))}, nil
	})
	for range 2 {
		got, err := e.srv.Sales.CancelOrder(ctx, o.Phone, id, "ya no lo quiere", "ia")
		if !errors.Is(err, sales.ErrCancellationReview) || got.Status != store.OrderInDropi {
			t.Fatalf("cancelación pendiente: estado %q, error %v", got.Status, err)
		}
	}
	alerts, err := e.srv.Store.OpenAlerts(ctx)
	if err != nil || len(alerts) != 1 || alerts[0].Kind != store.AlertCancellation {
		t.Fatalf("alertas: %+v, %v", alerts, err)
	}
	status = "CANCELADO"
	got, err := e.srv.Sales.CancelOrder(ctx, o.Phone, id, "ya no lo quiere", "ia")
	if err != nil || got.Status != store.OrderCancelled {
		t.Fatalf("cancelación confirmada: estado %q, error %v", got.Status, err)
	}
}

func TestApproveCreatesTheOrderInDropiOnlyOnce(t *testing.T) {
	f := newDropiOrdersFake(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456") // also switches Dropi to "api" mode
	id := pendingOrder(t, e, store.OrderPendingApprove, "555")

	r := e.do("POST", orderURL(id, "aprobar"), nil)
	if r.Code != 200 {
		t.Fatalf("aprobar: %d %s", r.Code, r.Body)
	}
	out := r.json(t)
	d := out["dropi"].(map[string]any)
	if d["estado"] != "creado" || out["status"] != store.OrderInDropi || out["dropi_order_id"] != "9912" {
		t.Fatalf("debía quedar creado en Dropi: %+v", out)
	}
	if f.count() != 1 {
		t.Fatalf("se esperaba 1 orden en Dropi, hay %d", f.count())
	}
	// What was sent follows the order: name split, COD, product id, carrier.
	if f.last["name"] != "Ana María" || f.last["surname"] != "Pérez Gómez" || f.last["rate_type"] != "CON RECAUDO" || f.last["distributionCompany"] != "Envía" {
		t.Fatalf("payload: %+v", f.last)
	}
	if prods := f.last["products"].([]any); prods[0].(map[string]any)["id"] != "555" {
		t.Fatalf("producto: %+v", f.last["products"])
	}

	// A second click (or a retry) must NEVER create a second order.
	r = e.do("POST", orderURL(id, "crear-en-dropi"), nil)
	if r.Code != 400 || !strings.Contains(r.Body, "no se crea otra") {
		t.Fatalf("segundo intento: %d %s", r.Code, r.Body)
	}
	if f.count() != 1 {
		t.Fatalf("no debe duplicarse: %d órdenes", f.count())
	}
}

func TestDropiFailureDoesNotUndoTheApproval(t *testing.T) {
	f := newDropiOrdersFake(t, "tok-dropi-123456")
	f.failing = true
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456")
	id := pendingOrder(t, e, store.OrderPendingApprove, "555")

	r := e.do("POST", orderURL(id, "aprobar"), nil)
	if r.Code != 200 {
		t.Fatalf("aprobar debe responder 200 aunque Dropi falle: %d %s", r.Code, r.Body)
	}
	out := r.json(t)
	if out["status"] != store.OrderApproved || out["dropi"].(map[string]any)["estado"] != "error" {
		t.Fatalf("debía quedar aprobado con error de Dropi: %+v", out)
	}
	alerts, _ := e.srv.Store.OpenAlerts(t.Context())
	found := false
	for _, a := range alerts {
		found = found || (a.OrderID == id && strings.Contains(a.Message, "NO se creó en Dropi"))
	}
	if !found {
		t.Fatalf("debe dejar una alerta para que el dueño lo vea: %+v", alerts)
	}

	// Once Dropi works again the retry button creates it.
	f.mu.Lock()
	f.failing = false
	f.mu.Unlock()
	r = e.do("POST", orderURL(id, "crear-en-dropi"), nil)
	if r.Code != 200 || f.count() != 1 {
		t.Fatalf("reintento: %d %s (órdenes=%d)", r.Code, r.Body, f.count())
	}
}

func TestManualModeNeverCallsDropiOrders(t *testing.T) {
	f := newDropiOrdersFake(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456")
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"dropi": map[string]any{"modo": "manual"}}); r.Code != 200 {
		t.Fatalf("modo manual: %d %s", r.Code, r.Body)
	}
	id := pendingOrder(t, e, store.OrderPendingApprove, "555")
	out := e.do("POST", orderURL(id, "aprobar"), nil).json(t)
	if out["status"] != store.OrderApproved || out["dropi"].(map[string]any)["estado"] != "no_automatico" || f.count() != 0 {
		t.Fatalf("modo manual no debe crear nada en Dropi: %+v (órdenes=%d)", out, f.count())
	}
}

func TestCreateInDropiExplainsWhatIsMissing(t *testing.T) {
	f := newDropiOrdersFake(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456")
	id := pendingOrder(t, e, store.OrderApproved, "") // product without Dropi id
	r := e.do("POST", orderURL(id, "crear-en-dropi"), nil)
	if r.Code != 400 || !strings.Contains(r.Body, "ID de Dropi del producto") || f.count() != 0 {
		t.Fatalf("debía explicar qué falta sin llamar a Dropi: %d %s", r.Code, r.Body)
	}
	// Not approved yet: refuse.
	id2 := pendingOrder(t, e, store.OrderPendingApprove, "555")
	if r := e.do("POST", orderURL(id2, "crear-en-dropi"), nil); r.Code != 400 || !strings.Contains(r.Body, "aprobados") || f.count() != 0 {
		t.Fatalf("sin aprobar: %d %s", r.Code, r.Body)
	}
}

func TestSandboxNeverCreatesRealOrders(t *testing.T) {
	f := newDropiOrdersFake(t, "tok-dropi-123456")
	e := newEnv(t, "")
	if r := e.do("PUT", "/api/ajustes/dropi", map[string]any{"token": "tok-dropi-123456", "sandbox": true, "origen_departamento": "Cundinamarca", "origen_ciudad": "Bogotá"}); r.Code != 200 {
		t.Fatalf("guardar: %d %s", r.Code, r.Body)
	}
	id := pendingOrder(t, e, store.OrderApproved, "555")
	r := e.do("POST", orderURL(id, "crear-en-dropi"), nil)
	if r.Code != 400 || !strings.Contains(r.Body, "entorno de pruebas") || f.count() != 0 {
		t.Fatalf("sandbox: %d %s", r.Code, r.Body)
	}
}

func TestOwnerCanPickTheCarrierAndItSticks(t *testing.T) {
	newDropiOrdersFake(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456")
	id := pendingOrder(t, e, store.OrderPendingApprove, "555")

	// An edit prices the order with Dropi's quotes (Envía is cheaper: 14.000).
	if r := e.do("POST", orderURL(id, "editar"), map[string]any{"ciudad": "Medellín"}); r.Code != 200 {
		t.Fatalf("editar: %d %s", r.Code, r.Body)
	}
	o, _ := e.srv.Store.GetOrder(t.Context(), id)
	if o.Carrier != "Envía" {
		t.Fatalf("recomendada: %s", o.Carrier)
	}

	// The owner prefers Coordinadora (2 days).
	r := e.do("POST", orderURL(id, "transportadora"), map[string]any{"transportadora": "coordinadora"})
	if r.Code != 200 {
		t.Fatalf("elegir: %d %s", r.Code, r.Body)
	}
	o, _ = e.srv.Store.GetOrder(t.Context(), id)
	var pr map[string]any
	_ = json.Unmarshal([]byte(o.ProfitJSON), &pr)
	if o.Carrier != "Coordinadora" || pr["flete"].(float64) != 19000 || pr["transportadora_manual"] != "coordinadora" || pr["dias_entrega"].(float64) != 2 {
		t.Fatalf("elegida a mano: carrier=%s %+v", o.Carrier, pr)
	}

	// Editing the address later must NOT silently undo the owner's choice.
	e.do("POST", orderURL(id, "editar"), map[string]any{"direccion": "Carrera 5 # 6-7"})
	o, _ = e.srv.Store.GetOrder(t.Context(), id)
	if o.Carrier != "Coordinadora" {
		t.Fatalf("la elección manual debe conservarse: %s", o.Carrier)
	}

	// Back to automatic.
	e.do("POST", orderURL(id, "transportadora"), map[string]any{"transportadora": ""})
	o, _ = e.srv.Store.GetOrder(t.Context(), id)
	if o.Carrier != "Envía" {
		t.Fatalf("automática: %s", o.Carrier)
	}

	// A carrier that does not exist, or one Dropi did not quote, is refused.
	if r := e.do("POST", orderURL(id, "transportadora"), map[string]any{"transportadora": "noexiste"}); r.Code != 400 {
		t.Fatalf("inexistente: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", orderURL(id, "transportadora"), map[string]any{"transportadora": "tcc"}); r.Code != 400 || !strings.Contains(r.Body, "no cubre") {
		t.Fatalf("sin cobertura: %d %s", r.Code, r.Body)
	}
	o, _ = e.srv.Store.GetOrder(t.Context(), id)
	if o.Carrier != "Envía" {
		t.Fatalf("un intento fallido no debe cambiar el pedido: %s", o.Carrier)
	}
}

func TestSplitName(t *testing.T) {
	for in, want := range map[string][2]string{
		"Ana":                    {"Ana", "."},
		"Ana Pérez":              {"Ana", "Pérez"},
		"Ana Pérez Gómez":        {"Ana", "Pérez Gómez"},
		"Ana María Pérez Gómez":  {"Ana María", "Pérez Gómez"},
		"  Luis   Carlos  Diaz ": {"Luis", "Carlos Diaz"},
	} {
		if n, s := splitName(in); n != want[0] || s != want[1] {
			t.Fatalf("%q -> %q / %q", in, n, s)
		}
	}
}

func TestDeleteTestOrders(t *testing.T) {
	e := newEnv(t, "")
	ctx := t.Context()
	real := pendingOrder(t, e, store.OrderPendingApprove, "555")
	sim1, _ := e.srv.Store.SaveOrder(ctx, store.Order{Phone: "sim-111", Status: store.OrderPendingApprove, ProductSKU: "x", ProductName: "x", Units: 1, Total: 1000})
	sim2, _ := e.srv.Store.SaveOrder(ctx, store.Order{Phone: "sim-222", Status: store.OrderApproved, ProductSKU: "x", ProductName: "x", Units: 1, Total: 1000})
	simDropi, _ := e.srv.Store.SaveOrder(ctx, store.Order{Phone: "sim-333", Status: store.OrderInDropi, ProductSKU: "x", ProductName: "x", Units: 1, Total: 1000, DropiOrderID: "77"})
	_, _ = e.srv.Store.AddAlert(ctx, store.Alert{Phone: "sim-111", OrderID: sim1.ID, Kind: "x", Message: "m"})

	// Bulk clean: removes simulator orders, keeps real ones and those already in Dropi.
	r := e.do("POST", "/api/pedidos/borrar-simulador", nil)
	if r.Code != 200 || r.json(t)["borrados"] != float64(2) {
		t.Fatalf("limpiar: %d %s", r.Code, r.Body)
	}
	if _, err := e.srv.Store.GetOrder(ctx, sim1.ID); err == nil {
		t.Fatal("el pedido del simulador debía borrarse")
	}
	if _, err := e.srv.Store.GetOrder(ctx, sim2.ID); err == nil {
		t.Fatal("el segundo pedido del simulador debía borrarse")
	}
	if _, err := e.srv.Store.GetOrder(ctx, real); err != nil {
		t.Fatal("el pedido real no se toca")
	}
	if _, err := e.srv.Store.GetOrder(ctx, simDropi.ID); err != nil {
		t.Fatal("un pedido que ya está en Dropi no se borra en bloque")
	}
	if a, _ := e.srv.Store.OpenAlerts(ctx); len(a) != 0 {
		t.Fatalf("las alertas del pedido borrado deben irse: %+v", a)
	}

	// Single delete works, and a missing order is a clean error.
	r = e.do("DELETE", "/api/pedidos/"+strconv.FormatInt(real, 10), nil)
	if r.Code != 200 {
		t.Fatalf("borrar uno: %d %s", r.Code, r.Body)
	}
	if r = e.do("DELETE", "/api/pedidos/"+strconv.FormatInt(real, 10), nil); r.Code == 200 {
		t.Fatal("borrar uno inexistente debe fallar")
	}
}
