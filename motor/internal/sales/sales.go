// Package sales owns the order lifecycle. It is the single place where an
// order changes state, so the AI agent, the owner's panel and the payment
// webhooks all go through the same rules.
//
// The AI never decides money: it reports what the customer said, and this
// package validates the data, applies the zone rule, computes the advance and
// the expected profit, and applies the owner's approval rules.
package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/geo"
	"github.com/michiTrader/dropshipper/motor/internal/rules"
	"github.com/michiTrader/dropshipper/motor/internal/shipping"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// Notifier sends a message to a customer on behalf of the system (implemented
// by the conversation engine, which knows about WhatsApp and the simulator).
type Notifier interface {
	NotifyCustomer(ctx context.Context, phone, text string) error
	NotifyOwner(ctx context.Context, text string)
}

// PaymentLinker creates automatic payment links (Wompi). Optional.
type PaymentLinker interface {
	LinksAvailable() bool
	CreateLink(ctx context.Context, reference, description string, amount int64) (id, url string, err error)
}

// Service is the order lifecycle.
type Service struct {
	Store    *store.Store
	Catalog  *catalog.Catalog
	Zones    *rules.ZoneRules
	Negocio  *config.Live
	Notifier Notifier
	Payments PaymentLinker // nil or unavailable = manual payments (Bre-B / Bancolombia + comprobante)
	// Shipping picks the carrier and freight per order (Dropi quote when
	// connected, product estimate otherwise). Optional.
	Shipping *shipping.Service
	Dropi    func() dropi.API
	Now      func() time.Time
	// AfterAutoApproval can hand an automatically approved order off to dispatch.
	AfterAutoApproval func(context.Context, store.Order) store.Order
	ManualOnly        bool // startup guard; no automatic real dispatch in the private pilot

	mu         sync.Mutex // serialises state changes (webhook vs. owner vs. agent)
	dispatchMu sync.Mutex // serialises creating a Dropi order with cancellation
}

// Manual reports whether real orders must wait for the owner. The startup
// guard always wins; otherwise the owner chooses the mode in Ajustes.
func (s *Service) Manual() bool {
	return s.ManualOnly || s.neg().Conversacion.ModoManualAsistido
}

// LockDispatch prevents a cancellation from racing the Dropi handoff.
func (s *Service) LockDispatch() func() {
	s.dispatchMu.Lock()
	return s.dispatchMu.Unlock
}

// neg returns the current business configuration (hot-reloadable).
func (s *Service) neg() config.Negocio {
	if s.Negocio == nil {
		return config.DefaultNegocio()
	}
	return s.Negocio.Get()
}

// DraftInput is what the seller agent learned from the chat. Empty fields
// keep the value already stored.
type DraftInput struct {
	OrderID      int64  `json:"pedido_id,omitempty"`
	Quantity     int    `json:"cantidad,omitempty"`
	ProductSKU   string `json:"producto_sku"`
	OfferID      string `json:"oferta_id"`
	Name         string `json:"nombre_completo"`
	IDNumber     string `json:"cedula,omitempty"` // optional: no longer requested
	Phone        string `json:"celular"`
	Department   string `json:"departamento"`
	City         string `json:"ciudad"`
	Neighborhood string `json:"barrio"`
	Address      string `json:"direccion"`
	References   string `json:"referencias"`
	Email        string `json:"email"`
	Notes        string `json:"notas"`
	// NewOrder: the customer explicitly confirmed they want ANOTHER order while
	// a previous one is still on its way. Without it no second order is made.
	NewOrder bool `json:"nuevo_pedido,omitempty"`
}

// DraftResult tells the agent what is still missing and what the order looks like.
type DraftResult struct {
	// ExistingOrder is true when nothing was created because the customer
	// already has an order in flight (see UpsertDraft).
	ExistingOrder  bool            `json:"pedido_existente,omitempty"`
	OrderID        int64           `json:"pedido_id"`
	Status         string          `json:"estado"`
	Missing        []string        `json:"faltan"`
	Warnings       []string        `json:"advertencias,omitempty"`
	Offer          string          `json:"oferta,omitempty"`
	Total          int64           `json:"total,omitempty"`
	Zone           *rules.Decision `json:"envio,omitempty"`
	Summary        string          `json:"resumen_para_confirmar,omitempty"`
	ReadyToConfirm bool            `json:"listo_para_confirmar"`
	Instruction    string          `json:"instruccion"`
}

// UpsertDraft creates or updates the open order of a phone with the data the
// customer gave. It never moves an order forward on its own (except back to
// draft when shipping data changes after a confirmation).
func (s *Service) UpsertDraft(ctx context.Context, phone string, in DraftInput) (DraftResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, err := s.Store.OpenOrderFor(ctx, phone)
	if in.OrderID != 0 {
		o, err = s.Store.GetOrder(ctx, in.OrderID)
		if err != nil || o.Phone != phone || (o.Status != store.OrderDraft && o.Status != store.OrderAwaitPayment && o.Status != store.OrderPendingApprove) {
			return DraftResult{}, errors.New("ese pedido no está abierto para este cliente")
		}
	} else if in.NewOrder && err == nil && o.Status != store.OrderDraft {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		// A customer who already has an order on its way and says "sí" again
		// is almost always asking about THAT order: never open a second one
		// unless they explicitly asked for it.
		if !in.NewOrder {
			if prev, ok := s.inFlight(ctx, phone); ok {
				return DraftResult{
					OrderID: prev.ID, Status: prev.Status, ExistingOrder: true,
					Instruction: "NO se creó ningún pedido nuevo: el cliente ya tiene el pedido #" + fmt.Sprint(prev.ID) + ". " + StatusNote(prev) +
						" Díselo con calidez y explícale que debe esperar la guía (no prometas fecha exacta). Si el cliente quiere comprar OTRA vez, pregúntale de forma explícita si desea un segundo pedido además del anterior; solo si lo confirma, vuelve a llamar guardar_datos_pedido con nuevo_pedido=true.",
				}, nil
			}
		}
		p := s.productFor(in.ProductSKU)
		o = store.Order{Phone: phone, Status: store.OrderDraft, ProductSKU: p.SKU, ProductName: p.Name}
	} else if err != nil {
		return DraftResult{}, err
	}
	if o.Status != store.OrderDraft && in.changesOrder(o) {
		// Data changes after confirmation go back to draft so the customer
		// re-confirms and the owner never approves stale data. A confirmed
		// payment is kept (the money is real).
		o.Status = store.OrderDraft
		o.ConfirmedAt = nil
		if o.PaymentStatus != store.PayConfirmed {
			o.PaymentStatus = store.PayNotApplicable
		}
		_ = s.Store.ResolveOrderAlerts(ctx, o.ID)
	}

	var warnings []string
	product, ok := s.Catalog.Get(o.ProductSKU)
	if !ok {
		product = s.Catalog.Default()
	}
	// The customer may switch product before confirming: a draft takes the
	// product the agent names (its offers and price then change with it).
	if v := strings.TrimSpace(in.ProductSKU); v != "" && o.Status == store.OrderDraft && !strings.EqualFold(v, o.ProductSKU) {
		if np, ok := s.Catalog.Get(v); ok && np.Active {
			product = np
			o.ProductSKU, o.ProductName = np.SKU, np.Name
			o.OfferID, o.OfferLabel, o.Units, o.Total = "", "", 0, 0
		} else {
			warnings = append(warnings, fmt.Sprintf("producto_sku %q no existe o no está activo; usa uno de los productos del catálogo", v))
		}
	}
	if v := strings.TrimSpace(in.OfferID); v != "" {
		if offer, ok := product.Offer(v); ok && !offer.Minimum {
			o.OfferID, o.OfferLabel, o.Units, o.Total = offer.ID, offer.Label, offer.Units, offer.Price
		} else {
			warnings = append(warnings, fmt.Sprintf("oferta_id %q no existe; usa una de las ofertas del catálogo", v))
		}
	}
	if in.Quantity != 0 {
		if in.Quantity < 1 || o.Status != store.OrderDraft {
			return DraftResult{}, errors.New("indica una cantidad positiva para un borrador")
		}
		total, err := s.VolumeQuote(ctx, phone, product.SKU, in.Quantity, o.ID)
		if err != nil {
			return DraftResult{}, err
		}
		o.Units, o.Total, o.OfferID, o.OfferLabel = in.Quantity, total, volumeOffer, fmt.Sprintf("%d unidades", in.Quantity)
	}
	var concession store.ChatDiscount
	if o.Status == store.OrderDraft && o.Total > 0 && o.Units > 0 {
		var priceErr error
		o.Total, concession, priceErr = s.discountedPrice(ctx, phone, o.ProductSKU, o.Units, o.ID, o.Total)
		if priceErr != nil {
			return DraftResult{}, priceErr
		}
	}
	set := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" {
			*dst = v
		}
	}
	set(&o.CustomerName, titleCase(in.Name))
	if v := digits(in.IDNumber); v != "" {
		o.CustomerIDNumber = v // only if the customer volunteers it
	}
	if v := strings.TrimSpace(in.Email); v != "" {
		if sug, bad := EmailProblem(v); bad {
			if sug != "" {
				warnings = append(warnings, fmt.Sprintf("el correo %q parece mal escrito; NO lo guardé. Pregúntale al cliente si quiso decir %q y guárdalo solo cuando lo confirme", v, sug))
			} else {
				warnings = append(warnings, fmt.Sprintf("el correo %q no parece válido; NO lo guardé. Pídele que lo escriba de nuevo con calma (ej: nombre@gmail.com)", v))
			}
			in.Email = ""
		}
	}
	phoneAsked := strings.TrimSpace(in.Phone) != ""
	if phoneAsked {
		norm, ok := NormalizeCOPhone(in.Phone)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("el celular %q no parece un móvil colombiano (10 dígitos que empiezan por 3); NO lo guardé. Pídeselo de nuevo", strings.TrimSpace(in.Phone)))
		} else {
			o.CustomerPhone = norm
		}
	}
	set(&o.Department, in.Department)
	set(&o.City, in.City)
	set(&o.Neighborhood, in.Neighborhood)
	set(&o.Address, in.Address)
	set(&o.AddressRefs, in.References)
	set(&o.Email, in.Email)
	set(&o.Notes, in.Notes)
	if o.CustomerPhone == "" && !phoneAsked {
		// The WhatsApp number is a valid default contact phone.
		if norm, ok := NormalizeCOPhone(phone); ok {
			o.CustomerPhone = norm
		}
	}
	pol := s.neg().Pedidos
	if pol.NombreCompleto {
		if v := strings.TrimSpace(in.Name); v != "" && len(strings.Fields(v)) < 2 {
			warnings = append(warnings, "el nombre tiene una sola palabra; el negocio pide nombre y apellido para la guía de envío")
		}
	}
	// The customer is normally only asked for the city: the department comes
	// from DIVIPOLA and both names are stored the official way, so the zone
	// rule and Dropi always match. A shared name ("La Unión") needs the
	// department, and the policy can ask for it always instead of deducing it.
	if city := strings.TrimSpace(o.City); city != "" {
		tieneDepto := strings.TrimSpace(o.Department) != ""
		switch m, ok := geo.Find(o.Department, city); {
		case !ok:
			warnings = append(warnings, fmt.Sprintf("no reconozco la ciudad o municipio %q; confirma con el cliente cómo se escribe (y su departamento)", city))
		case tieneDepto:
			o.Department, o.City = m.Department, m.Name
		case pol.PideDepartamento():
			// The policy asks for the department: keep it empty so the
			// missing-data list requests it.
		case geo.Ambiguous(city):
			warnings = append(warnings, fmt.Sprintf("hay varios municipios llamados %q en Colombia; pregunta al cliente de qué departamento es", city))
		default:
			o.Department, o.City = m.Department, m.Name
		}
	}
	s.applyGenericEmail(&o)
	if o.Address != "" && !looksLikeAddress(o.Address) {
		warnings = append(warnings, "la dirección no tiene un número claro; pide la dirección exacta (ej: Calle 10 # 20-30) para evitar una devolución")
	}

	var zone *rules.Decision
	if o.Department != "" && o.City != "" && o.Total > 0 {
		d := s.Zones.Decide(rules.Destination{Department: o.Department, City: o.City, Neighborhood: o.Neighborhood}, o.Total)
		zone = &d
		s.applyZone(ctx, &o, d, product)
		if !d.Matched {
			warnings = append(warnings, "no reconozco el departamento; verifica que esté bien escrito (se aplicó la regla por defecto, con anticipo)")
		}
	}

	o, err = s.Store.SaveOrder(ctx, o)
	if err != nil {
		return DraftResult{}, err
	}
	if concession.SKU != "" && concession.OrderID == 0 {
		if err := s.Store.BindChatDiscount(ctx, phone, concession, o.ID); err != nil {
			return DraftResult{}, err
		}
	}
	missing := s.missingFor(o)
	res := DraftResult{
		OrderID: o.ID, Status: o.Status, Missing: missing, Warnings: warnings,
		Offer: o.OfferLabel, Total: o.Total, Zone: zone,
		ReadyToConfirm: len(missing) == 0 && len(warnings) == 0,
	}
	switch {
	case len(missing) > 0:
		res.Instruction = s.neg().Pedidos.AskInstruction(missing)
	case len(warnings) > 0:
		res.Instruction = "Aclara con el cliente las advertencias antes de confirmar."
	default:
		res.Summary = s.Summary(o)
		res.Instruction = "Envía al cliente el resumen_para_confirmar TAL CUAL (puedes agregar una frase corta antes) y pregúntale si todo está correcto. Nunca redactes tu propio resumen. Cuando responda que sí, llama confirmar_pedido en esa misma respuesta."
	}
	if o.Status == store.OrderDraft {
		_ = s.Store.SetStage(ctx, phone, "datos")
	}
	return res, nil
}

// productFor returns the active product with that SKU, else the default one.
func (s *Service) productFor(sku string) catalog.Product {
	if sku = strings.TrimSpace(sku); sku != "" {
		if p, ok := s.Catalog.Get(sku); ok && p.Active {
			return p
		}
	}
	return s.Catalog.Default()
}

func (in DraftInput) changesOrder(o store.Order) bool {
	ch := func(newV, old string) bool {
		newV = strings.TrimSpace(newV)
		return newV != "" && !strings.EqualFold(newV, old)
	}
	return (in.Quantity != 0 && in.Quantity != o.Units) || ch(in.OfferID, o.OfferID) || ch(in.ProductSKU, o.ProductSKU) || ch(in.Department, o.Department) || ch(in.City, o.City) ||
		ch(in.Address, o.Address) || ch(in.Neighborhood, o.Neighborhood) || ch(titleCase(in.Name), o.CustomerName) ||
		ch(in.Email, o.Email)
}

// Profit is the economics stored with each order (shown on the approval card).
type Profit struct {
	Result         rules.ProfitResult `json:"rentabilidad"`
	TargetCPA      int64              `json:"cpa_objetivo"`
	CostConfirmed  bool               `json:"costo_confirmado"`
	ExpectedUSD    float64            `json:"ganancia_esperada_usd"`
	ReturnRateUsed float64            `json:"tasa_devolucion_usada"`
	// Freight used in the numbers and where it came from ("dropi" | "estimado").
	Freight       int64  `json:"flete"`
	FreightSource string `json:"fuente_flete"`
	// Carriers compared for this destination, best first.
	Carriers       []shipping.Option `json:"transportadoras,omitempty"`
	CarrierWarning string            `json:"advertencia_transportadora,omitempty"`
	// Breakdown of the money, so the panel can explain it in plain words.
	ProductCost int64 `json:"costo_producto"` // supplier cost x units
	// Delivery time of the chosen carrier and how the choice was made.
	Days          int    `json:"dias_entrega"`
	DaysSource    string `json:"fuente_dias,omitempty"`
	Criterion     string `json:"criterio,omitempty"`
	MaxDays       int    `json:"max_dias,omitempty"`
	NoneInTime    bool   `json:"ninguna_a_tiempo,omitempty"`
	RecommendedID string `json:"recomendada_id,omitempty"`
	// ManualCarrierID is set when the owner overrode the recommendation.
	ManualCarrierID string `json:"transportadora_manual,omitempty"`
}

// previousProfit reads the economics saved with the order (zero if none).
func previousProfit(o store.Order) Profit {
	var p Profit
	if o.ProfitJSON != "" {
		_ = json.Unmarshal([]byte(o.ProfitJSON), &p)
	}
	return p
}

func (s *Service) applyZone(ctx context.Context, o *store.Order, d rules.Decision, p catalog.Product) {
	o.Risk = d.Risk
	o.PaymentPolicy = d.Policy
	o.AdvanceAmount = d.AdvanceAmount
	o.CODAmount = d.CODAmount
	o.ZoneReason = d.Reason
	if len(d.Carriers) > 0 {
		o.Carrier = d.Carriers[0]
	}
	n := s.neg()
	prev := previousProfit(*o)
	freight, source := p.Freight, shipping.SourceEstimate
	var options []shipping.Option
	var warn string
	var chosen *shipping.Option
	var cmp shipping.Comparison
	if s.Shipping != nil {
		cmp = s.Shipping.Compare(ctx, shipping.Scenario{
			Department: o.Department, City: o.City, ProductID: p.DropiProductID, Price: o.Total, UnitCost: p.UnitCost, Units: o.Units,
			EstimatedFreight: p.Freight, Risk: d.Risk, Policy: d.Policy, AdvancePaid: d.AdvanceAmount, ZoneCarriers: d.Carriers,
		})
		options, warn = cmp.Options, cmp.Warning
		chosen = cmp.Best
		// The owner's manual choice wins while that carrier still serves the route.
		if prev.ManualCarrierID != "" {
			for i := range options {
				if options[i].ID == prev.ManualCarrierID {
					chosen = &options[i]
					break
				}
			}
		}
		if chosen != nil {
			o.Carrier, freight, source = chosen.Carrier, chosen.Freight, cmp.Source
		}
	}
	ret := rules.ReturnRateFor(n.Finanzas.TasaDevolucion, d.Risk, d.Policy)
	if t, ok := n.Carrier(o.Carrier); ok && t.TasaDevolucion > 0 {
		ret = rules.ReturnRateFor(t.TasaDevolucion, d.Risk, d.Policy)
	}
	pr := rules.Profit(rules.ProfitInput{
		Price: o.Total, UnitCost: p.UnitCost, Units: o.Units, Freight: freight,
		ReturnRate: ret, AdvancePaid: d.AdvanceAmount,
	})
	perOrder, _ := rules.MaxCPA(pr.BreakEvenCPA, n.Finanzas.MargenSeguridad, n.Finanzas.TasaConfirmacion)
	out := Profit{
		Result: pr, TargetCPA: perOrder, CostConfirmed: p.CostConfirmed,
		ExpectedUSD: rules.COPtoUSD(pr.ExpectedProfit, n.Finanzas.TRM), ReturnRateUsed: ret,
		Freight: freight, FreightSource: source, Carriers: options, CarrierWarning: warn,
		ProductCost: p.UnitCost * int64(maxInt(o.Units, 1)),
		Criterion:   cmp.Criterion, MaxDays: cmp.MaxDays, NoneInTime: cmp.NoneInTime,
	}
	if cmp.Best != nil {
		out.RecommendedID = cmp.Best.ID
	}
	if chosen != nil {
		out.Days, out.DaysSource = chosen.Days, chosen.DaysSource
		if prev.ManualCarrierID != "" && chosen.ID == prev.ManualCarrierID {
			out.ManualCarrierID = chosen.ID
		}
	}
	raw, _ := json.Marshal(out)
	o.ProfitJSON = string(raw)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// SetCarrier is the owner's choice of carrier for an order that is not yet
// shipped. An empty id goes back to the automatic recommendation. The money
// is recomputed with that carrier's freight.
func (s *Service) SetCarrier(ctx context.Context, orderID int64, carrierID, by string) (store.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		return o, err
	}
	if !o.Open() && o.Status != store.OrderApproved {
		return o, fmt.Errorf("el pedido #%d ya salió (estado %s): la transportadora ya no se puede cambiar", o.ID, o.Status)
	}
	if o.Department == "" || o.City == "" || o.Total <= 0 {
		return o, errors.New("faltan el destino y el valor del pedido para calcular con otra transportadora")
	}
	carrierID = strings.TrimSpace(carrierID)
	product, _ := s.Catalog.Get(o.ProductSKU)
	d := s.Zones.Decide(rules.Destination{Department: o.Department, City: o.City, Neighborhood: o.Neighborhood}, o.Total)
	// Keep a manual risk adjustment (the owner may have changed the payment rule).
	if o.Risk != "" && o.Risk != d.Risk && rules.ValidRisk(o.Risk) {
		pol := s.Zones.PolicyFor(o.Risk)
		d.Risk, d.Policy = o.Risk, pol.Pago
		d.AdvanceAmount, d.CODAmount = rules.Advance(pol, o.Total)
		d.Reason = o.ZoneReason
	}
	prev := previousProfit(o)
	if carrierID == "" {
		prev.ManualCarrierID = ""
	} else {
		t, ok := s.neg().Carrier(carrierID)
		if !ok {
			return o, fmt.Errorf("la transportadora %q no existe", carrierID)
		}
		if !t.Activa {
			return o, fmt.Errorf("%s está apagada en Envíos; enciéndela primero", t.Nombre)
		}
		prev.ManualCarrierID = t.ID
	}
	raw, _ := json.Marshal(prev)
	o.ProfitJSON = string(raw)
	s.applyZone(ctx, &o, d, product)
	if carrierID != "" && previousProfit(o).ManualCarrierID == "" {
		return o, errors.New("esa transportadora no cubre el destino del pedido (Dropi no la cotizó para esa ruta)")
	}
	o, err = s.Store.SaveOrder(ctx, o)
	if err == nil {
		what := "automática"
		if carrierID != "" {
			what = o.Carrier
		}
		s.Store.Audit(ctx, o.Phone, by, "transportadora_elegida", fmt.Sprintf("pedido %d: %s", o.ID, what))
	}
	return o, err
}

// ValidEmail is a pragmatic syntax check (the customer types it in a chat).
func ValidEmail(v string) bool { return config.ValidEmail(v) }

// Missing lists the required fields still empty.
//
// The customer is only asked for name, city and address: the phone comes from
// WhatsApp, the department is deduced from the city (DIVIPOLA) and the email
// falls back to the store's generic one. What still shows up here is what the
// seller really has to ask for.
func Missing(o store.Order) []string {
	var m []string
	add := func(cond bool, name string) {
		if cond {
			m = append(m, name)
		}
	}
	add(o.OfferID == "", "oferta (cuántos frascos)")
	add(o.CustomerName == "", "nombre")
	add(strings.TrimSpace(o.Email) == "", "correo electrónico")
	add(o.CustomerPhone == "", "celular")
	add(o.Department == "", "departamento")
	add(o.City == "", "ciudad o municipio")
	add(o.Address == "", "dirección")
	return m
}

// missingFor applies the order-data policy on top of the base requirements:
// the name label and the neighbourhood (only where the policy or a barrio
// rule of that city asks for it).
func (s *Service) missingFor(o store.Order) []string {
	p := s.neg().Pedidos
	m := Missing(o)
	if p.NombreCompleto {
		for i, v := range m {
			if v == "nombre" {
				m[i] = "nombre completo"
			}
		}
	}
	if o.Neighborhood == "" {
		switch p.Barrio {
		case config.PedidoBarrioSiempre:
			m = append(m, "barrio")
		case config.PedidoBarrioNunca:
		default:
			if s.Zones != nil && s.Zones.NeedsNeighborhood(o.City) {
				m = append(m, "barrio")
			}
		}
	}
	// The department comes from the city: asking for it before the city only
	// confuses the customer (unless the policy always asks for it).
	if p.Departamento != config.PedidoDepartamentoSiempre {
		hasCity := false
		for _, v := range m {
			if v == "ciudad o municipio" {
				hasCity = true
				break
			}
		}
		if hasCity {
			out := make([]string, 0, len(m))
			for _, v := range m {
				if v != "departamento" {
					out = append(out, v)
				}
			}
			m = out
		}
	}
	return m
}

// MissingFields is Missing with the store's order-data policy applied.
func (s *Service) MissingFields(o store.Order) []string { return s.missingFor(o) }

// applyGenericEmail fills the store's generic email when the customer did not
// give one and the policy does not ask for it, so the order always carries a
// client_email for Dropi.
func (s *Service) applyGenericEmail(o *store.Order) {
	if strings.TrimSpace(o.Email) != "" || s.neg().Pedidos.PedirCorreo {
		return
	}
	if g := strings.TrimSpace(s.neg().Pedidos.CorreoGenerico); g != "" {
		o.Email = g
	}
}

// Summary is the exact text the customer must confirm.
func (s *Service) Summary(o store.Order) string {
	var b strings.Builder
	b.WriteString("📦 *Resumen de tu pedido*\n")
	fmt.Fprintf(&b, "• %s: %s\n", o.ProductName, o.OfferLabel)
	fmt.Fprintf(&b, "• Total: $%s (envío gratis)\n", catalog.FormatCOP(o.Total))
	fmt.Fprintf(&b, "• Nombre: %s\n", o.CustomerName)
	fmt.Fprintf(&b, "• Celular: %s\n", o.CustomerPhone)
	// The generic email is internal: the customer only sees the one he gave.
	if e := strings.TrimSpace(o.Email); e != "" && !strings.EqualFold(e, strings.TrimSpace(s.neg().Pedidos.CorreoGenerico)) {
		fmt.Fprintf(&b, "• Correo: %s\n", e)
	}
	addr := o.Address
	if o.AddressRefs != "" {
		addr += " (" + o.AddressRefs + ")"
	}
	if o.Neighborhood != "" {
		addr += ", barrio " + o.Neighborhood
	}
	fmt.Fprintf(&b, "• Dirección: %s, %s, %s\n", addr, o.City, o.Department)
	switch o.PaymentPolicy {
	case rules.PayCOD:
		fmt.Fprintf(&b, "• Pago: contraentrega, pagas $%s al recibir", catalog.FormatCOP(o.CODAmount))
	case rules.PayPartial:
		fmt.Fprintf(&b, "• Pago: anticipo de $%s para despachar y $%s al recibir", catalog.FormatCOP(o.AdvanceAmount), catalog.FormatCOP(o.CODAmount))
	case rules.PayFullAdvance:
		fmt.Fprintf(&b, "• Pago: anticipado, $%s antes del despacho", catalog.FormatCOP(o.AdvanceAmount))
	}
	return b.String()
}

// ConfirmResult is what happens after the customer said "sí".
type ConfirmResult struct {
	OrderID        int64  `json:"pedido_id"`
	Status         string `json:"estado"`
	NeedsPayment   bool   `json:"requiere_pago"`
	Advance        int64  `json:"anticipo"`
	PaymentMessage string `json:"-"`
	Instruction    string `json:"instruccion"`
}

// ErrNotReady means the order cannot be confirmed yet.
var ErrNotReady = errors.New("pedido incompleto")

// Confirm records the customer's explicit confirmation. COD orders go to the
// owner's approval queue; advance orders wait for payment first.
func (s *Service) Confirm(ctx context.Context, phone string) (ConfirmResult, error) {
	return s.ConfirmOrder(ctx, phone, 0)
}

func (s *Service) ConfirmOrder(ctx context.Context, phone string, id int64) (ConfirmResult, error) {
	s.mu.Lock()
	if id == 0 {
		drafts, err := s.Store.DraftCount(ctx, phone)
		if err != nil || drafts > 1 {
			s.mu.Unlock()
			if err != nil {
				return ConfirmResult{}, err
			}
			return ConfirmResult{}, errors.New("identifica cuál de los borradores confirmó el cliente")
		}
	}
	o, err := s.Store.OpenOrderFor(ctx, phone)
	if id != 0 {
		o, err = s.Store.GetOrder(ctx, id)
		if err == nil && o.Phone != phone {
			err = store.ErrNotFound
		}
	}
	if err != nil {
		s.mu.Unlock()
		return ConfirmResult{}, fmt.Errorf("no hay un pedido abierto para confirmar; primero registra los datos con guardar_datos_pedido")
	}
	s.applyGenericEmail(&o)
	if missing := s.missingFor(o); len(missing) > 0 {
		s.mu.Unlock()
		return ConfirmResult{}, fmt.Errorf("%w: faltan %s", ErrNotReady, strings.Join(missing, ", "))
	}
	if o.PaymentPolicy == "" {
		s.mu.Unlock()
		return ConfirmResult{}, fmt.Errorf("%w: falta calcular el envío (departamento/ciudad)", ErrNotReady)
	}
	if o.Status != store.OrderDraft {
		s.mu.Unlock()
		return ConfirmResult{OrderID: o.ID, Status: o.Status,
			Instruction: "Este pedido ya estaba confirmado (estado " + o.Status + "). No lo confirmes de nuevo; responde lo que el cliente pregunte."}, nil
	}
	if err := s.VerifyVolumeOrder(ctx, o); err != nil {
		s.mu.Unlock()
		return ConfirmResult{}, err
	}
	t := s.now()
	o.ConfirmedAt = &t
	res := ConfirmResult{OrderID: o.ID}

	if o.AdvanceAmount > 0 && o.PaymentStatus != store.PayConfirmed {
		o.Status = store.OrderAwaitPayment
		if o.PaymentStatus != store.PayProofReceived {
			o.PaymentStatus = store.PayPending
		}
		if o.PaymentRef == "" {
			o.PaymentRef = fmt.Sprintf("PED%d-%04d", o.ID, t.Unix()%10000)
		}
		msg := s.paymentInstructions(ctx, &o)
		res.NeedsPayment, res.Advance, res.PaymentMessage = true, o.AdvanceAmount, msg
		res.Instruction = fmt.Sprintf("Pedido confirmado. El sistema envía AUTOMÁTICAMENTE, justo después de tu respuesta, un mensaje con los datos para pagar el anticipo de $%s. NO escribas números de cuenta, llaves ni links: solo agradece y dile que ahí le llegan los datos y que apenas pague envíe el comprobante (foto o captura) por este chat.", catalog.FormatCOP(o.AdvanceAmount))
		_ = s.Store.SetStage(ctx, phone, "esperando_pago")
	} else {
		o.Status = store.OrderPendingApprove
		s.scheduleApproval(&o, t)
		res.Instruction = "El cliente confirmó su pedido y sigue pendiente de aprobación. Agradece y avisa que le compartiremos la guía cuando salga. No prometas una fecha exacta."
		_ = s.Store.SetStage(ctx, phone, "cerrado")
	}
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return ConfirmResult{}, err
	}
	res.Status = o.Status
	s.Store.Audit(ctx, phone, "sistema", "pedido_confirmado", fmt.Sprintf("pedido %d -> %s", o.ID, o.Status))
	if o.Status == store.OrderPendingApprove {
		o = s.onReadyForApproval(ctx, o)
		res.Status = o.Status
		if o.ApprovedAt != nil {
			res.Instruction = "El pedido ya fue aprobado. Agradece sin repetir la confirmación. No inventes una guía ni prometas una fecha exacta."
		} else if o.AutoApprovalSince != nil {
			res.Instruction = "Confirma que registraste el pedido y que el cliente puede avisar por aquí si necesita cancelarlo antes de que pase a preparación. No digas que ya salió."
		}
	}
	return res, nil
}

func (s *Service) paymentInstructions(ctx context.Context, o *store.Order) string {
	amount := catalog.FormatCOP(o.AdvanceAmount)
	if s.neg().Pagos.Metodo == "wompi" && s.Payments != nil && s.Payments.LinksAvailable() {
		if o.PaymentLink == "" {
			desc := fmt.Sprintf("Anticipo pedido %d - %s", o.ID, o.ProductName)
			id, url, err := s.Payments.CreateLink(ctx, o.PaymentRef, desc, o.AdvanceAmount)
			if err != nil {
				// Fall back to manual instructions rather than losing the sale.
				s.Store.Audit(ctx, o.Phone, "sistema", "wompi_error", err.Error())
				return s.manualInstructions(*o)
			}
			o.PaymentLink = url
			o.PaymentRef = id
		}
		return fmt.Sprintf("💳 Para despachar tu pedido paga el anticipo de *$%s* aquí (Nequi, Bancolombia, PSE o tarjeta):\n%s\n\nApenas se apruebe el pago lo vemos automáticamente y despachamos ✅", amount, o.PaymentLink)
	}
	return s.manualInstructions(*o)
}

func (s *Service) manualInstructions(o store.Order) string {
	m := s.neg().Pagos.Manual
	var b strings.Builder
	fmt.Fprintf(&b, "💳 Para despachar tu pedido, el anticipo es de *$%s*.\n", catalog.FormatCOP(o.AdvanceAmount))
	if m.LlaveBreB != "" {
		fmt.Fprintf(&b, "\n🔑 *Llave Bre-B:* %s\n(La puedes pagar desde Bancolombia, Nequi, Daviplata o cualquier banco)\n", m.LlaveBreB)
	}
	if m.NumeroCuenta != "" {
		banco := m.Banco
		if banco == "" {
			banco = "Bancolombia"
		}
		fmt.Fprintf(&b, "\n🏦 *%s %s:* %s\n", banco, m.TipoCuenta, m.NumeroCuenta)
	}
	if m.Titular != "" {
		fmt.Fprintf(&b, "Titular: %s\n", m.Titular)
	}
	if m.LlaveBreB == "" && m.NumeroCuenta == "" {
		b.WriteString("\nEn un momento te compartimos los datos para el pago 🙏\n")
	}
	fmt.Fprintf(&b, "\nReferencia: %s\n", o.PaymentRef)
	if m.Instrucciones != "" {
		b.WriteString("\n" + strings.TrimSpace(m.Instrucciones) + "\n")
	}
	b.WriteString("\n📸 Cuando pagues, envíanos la foto o captura del comprobante por aquí y despachamos.")
	return b.String()
}

// RegisterProof records that the customer sent something that may be a
// payment receipt. The owner verifies it in the panel; nothing ships on a
// screenshot alone (fake receipts are common).
func (s *Service) RegisterProof(ctx context.Context, phone, mediaPath string) (store.Order, bool, error) {
	s.mu.Lock()
	o, err := s.Store.OpenOrderFor(ctx, phone)
	if err != nil || o.Status != store.OrderAwaitPayment {
		s.mu.Unlock()
		return o, false, nil
	}
	o.PaymentStatus = store.PayProofReceived
	o.PaymentProof = mediaPath
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return o, false, err
	}
	_ = s.Store.ResolvePhoneAlerts(ctx, phone, store.AlertPaymentProof)
	_, _ = s.Store.AddAlert(ctx, store.Alert{Phone: phone, OrderID: o.ID, Kind: store.AlertPaymentProof,
		Message: fmt.Sprintf("Comprobante recibido para el pedido #%d (anticipo $%s, ref %s). Verifica en tu banco y confirma el pago.", o.ID, catalog.FormatCOP(o.AdvanceAmount), o.PaymentRef)})
	s.notifyOwner(ctx, fmt.Sprintf("Comprobante recibido: pedido #%d de %s por $%s. Verifícalo en tu banco y confírmalo en el panel.", o.ID, o.CustomerName, catalog.FormatCOP(o.AdvanceAmount)))
	return o, true, nil
}

// ConfirmPayment marks the advance as paid (owner verified the receipt, or a
// signed Wompi webhook said APPROVED) and moves the order to approval.
func (s *Service) ConfirmPayment(ctx context.Context, orderID int64, by string) (store.Order, error) {
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	if o.PaymentStatus == store.PayConfirmed {
		s.mu.Unlock()
		return o, nil
	}
	if o.Status != store.OrderAwaitPayment && o.Status != store.OrderDraft {
		s.mu.Unlock()
		return o, fmt.Errorf("el pedido #%d está en estado %s, no esperando pago", o.ID, o.Status)
	}
	o.PaymentStatus = store.PayConfirmed
	if o.ConfirmedAt != nil {
		o.Status = store.OrderPendingApprove
		s.scheduleApproval(&o, s.now())
	}
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return o, err
	}
	_ = s.Store.ResolvePhoneAlerts(ctx, o.Phone, store.AlertPaymentProof)
	s.Store.Audit(ctx, o.Phone, by, "pago_confirmado", fmt.Sprintf("pedido %d anticipo %d", o.ID, o.AdvanceAmount))
	_ = s.Store.SetStage(ctx, o.Phone, "cerrado")
	s.notifyCustomer(ctx, o.Phone, s.neg().Mensajes.PagoRecibidoTexto(catalog.FormatCOP(o.AdvanceAmount)))
	if o.Status == store.OrderPendingApprove {
		o = s.onReadyForApproval(ctx, o)
	}
	return o, nil
}

// RejectPayment marks a payment proof as invalid (owner did not find the money).
func (s *Service) RejectPayment(ctx context.Context, orderID int64, by string) (store.Order, error) {
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	o.PaymentStatus = store.PayPending
	o.PaymentProof = ""
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err == nil {
		_ = s.Store.ResolvePhoneAlerts(ctx, o.Phone, store.AlertPaymentProof)
		s.Store.Audit(ctx, o.Phone, by, "pago_no_encontrado", fmt.Sprintf("pedido %d", o.ID))
	}
	return o, err
}

func (s *Service) scheduleApproval(o *store.Order, now time.Time) {
	o.AutoApprovalSince = nil
	if ok, _ := s.canAutoApprove(*o, s.neg().Autonomia); ok {
		o.AutoApprovalSince = &now
	}
}

func (s *Service) onReadyForApproval(ctx context.Context, o store.Order) store.Order {
	if o.AutoApprovalSince != nil {
		if s.neg().Autonomia.AutoEsperaMinutos == 0 {
			if approved, err := s.autoApprove(ctx, o.ID); err == nil {
				return approved
			}
		}
	} else if _, why := s.canAutoApprove(o, s.neg().Autonomia); why != "" {
		s.Store.Audit(ctx, o.Phone, "sistema", "sin_auto_aprobacion", why)
	}
	_, _ = s.Store.AddAlert(ctx, store.Alert{Phone: o.Phone, OrderID: o.ID, Kind: store.AlertApproval,
		Message: fmt.Sprintf("Pedido #%d listo para aprobar: %s, %s ($%s, %s).", o.ID, o.CustomerName, o.City, catalog.FormatCOP(o.Total), o.PaymentPolicy)})
	if o.AutoApprovalSince == nil {
		s.notifyOwner(ctx, fmt.Sprintf("Nuevo pedido por aprobar #%d: %s · %s · $%s · %s", o.ID, o.CustomerName, o.City, catalog.FormatCOP(o.Total), o.PaymentPolicy))
	}
	return o
}

func (s *Service) canAutoApprove(o store.Order, a config.Autonomia) (bool, string) {
	if s.Manual() || !a.AutoAprobarPedidos {
		return false, ""
	}
	if p, ok := s.Catalog.Get(o.ProductSKU); !ok || !p.CostConfirmed {
		return false, "costo del producto sin confirmar"
	}
	if a.AutoMaxValor > 0 && o.Total > a.AutoMaxValor {
		return false, "valor mayor al límite de auto-aprobación"
	}
	if a.AutoSoloCOD && o.PaymentPolicy != rules.PayCOD {
		return false, "solo se auto-aprueba contraentrega"
	}
	if a.AutoSoloRiesgoBajo && o.Risk != rules.RiskNormal {
		return false, "solo se auto-aprueba riesgo normal"
	}
	return true, ""
}

func (s *Service) autoApprove(ctx context.Context, id int64) (store.Order, error) {
	o, err := s.Approve(ctx, id, "ia-auto")
	if err == nil && s.AfterAutoApproval != nil {
		o = s.AfterAutoApproval(ctx, o)
	}
	return o, err
}

// AutoApprovalPreview explains whether an order like this one would be
// approved automatically, and why not when it would not.
type AutoApprovalPreview struct {
	Aprobaria       bool   `json:"aprobaria"`
	Motivo          string `json:"motivo"`
	EsperaMinutos   int    `json:"espera_minutos"`
	ModoManual      bool   `json:"modo_manual"`
	AutoActivo      bool   `json:"auto_aprobar_activo"`
	Total           int64  `json:"total"`
	Riesgo          string `json:"riesgo"`
	PoliticaPago    string `json:"politica_pago"`
	Anticipo        int64  `json:"anticipo"`
	Contraentrega   int64  `json:"contraentrega"`
	CostoConfirmado bool   `json:"costo_confirmado"`
}

// PreviewAutoApproval runs the same checks the engine uses before approving an
// order on its own, without touching it or waiting.
func (s *Service) PreviewAutoApproval(o store.Order) AutoApprovalPreview {
	a := s.neg().Autonomia
	var costOk bool
	if p, ok := s.Catalog.Get(o.ProductSKU); ok {
		costOk = p.CostConfirmed
	}
	out := AutoApprovalPreview{
		EsperaMinutos: a.AutoEsperaMinutos, ModoManual: s.Manual(), AutoActivo: a.AutoAprobarPedidos,
		Total: o.Total, Riesgo: o.Risk, PoliticaPago: o.PaymentPolicy,
		Anticipo: o.AdvanceAmount, Contraentrega: o.CODAmount, CostoConfirmado: costOk,
	}
	if out.ModoManual {
		out.Motivo = "El modo manual asistido (o el servidor) exige tu aprobación."
		return out
	}
	if !a.AutoAprobarPedidos {
		out.Motivo = "La aprobación automática está apagada."
		return out
	}
	if ok, why := s.canAutoApprove(o, a); !ok {
		out.Motivo = "No cumple las reglas: " + why + "."
		return out
	}
	out.Aprobaria = true
	if out.EsperaMinutos > 0 {
		out.Motivo = fmt.Sprintf("Se aprobaría sola a los %d minutos si el cliente no cancela antes.", out.EsperaMinutos)
	} else {
		out.Motivo = "Se aprobaría sola de inmediato."
	}
	return out
}

// ProcessAutoApprovals resumes eligible orders from the database after a restart.
func (s *Service) ProcessAutoApprovals(ctx context.Context) {
	a := s.neg().Autonomia
	if s.Manual() || !a.AutoAprobarPedidos {
		return
	}
	orders, err := s.Store.DueAutoApprovals(ctx, s.now().Add(-time.Duration(a.AutoEsperaMinutos)*time.Minute))
	if err != nil {
		return
	}
	for _, o := range orders {
		if ctx.Err() != nil {
			return
		}
		_, _ = s.autoApprove(ctx, o.ID)
	}
}

// Approve is the owner's "Aceptar" button.
func (s *Service) Approve(ctx context.Context, orderID int64, by string) (store.Order, error) {
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	if o.Status != store.OrderPendingApprove {
		s.mu.Unlock()
		return o, fmt.Errorf("el pedido #%d está en estado %q; solo se aprueban pedidos 'por_aprobar'", o.ID, o.Status)
	}
	if by == "ia-auto" {
		a := s.neg().Autonomia
		ok, _ := s.canAutoApprove(o, a)
		if !ok || o.AutoApprovalSince == nil || s.now().Before(o.AutoApprovalSince.Add(time.Duration(a.AutoEsperaMinutos)*time.Minute)) {
			s.mu.Unlock()
			return o, errors.New("el pedido no está listo para la aprobación automática")
		}
		if a.AutoEsperaMinutos > 0 {
			contact, err := s.Store.GetContact(ctx, o.Phone)
			if (err == nil && (contact.AIPaused || contact.Archived)) || (err != nil && !errors.Is(err, store.ErrNotFound)) {
				s.mu.Unlock()
				return o, errors.New("el chat requiere revisión antes de aprobar")
			}
			if _, err := s.Store.PendingReply(ctx, o.Phone); !errors.Is(err, store.ErrNotFound) {
				s.mu.Unlock()
				return o, errors.New("hay mensajes por revisar antes de aprobar")
			}
		}
	}
	if missing := s.missingFor(o); len(missing) > 0 {
		s.mu.Unlock()
		return o, fmt.Errorf("faltan datos: %s", strings.Join(missing, ", "))
	}
	if o.AdvanceAmount > 0 && o.PaymentStatus != store.PayConfirmed {
		s.mu.Unlock()
		return o, fmt.Errorf("el anticipo de $%s no está confirmado", catalog.FormatCOP(o.AdvanceAmount))
	}
	t := s.now()
	o.Status, o.ApprovedAt = store.OrderApproved, &t
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return o, err
	}
	_ = s.Store.ResolveOrderAlerts(ctx, o.ID)
	s.Store.Audit(ctx, o.Phone, by, "pedido_aprobado", fmt.Sprintf("pedido %d", o.ID))
	name := ""
	if f := strings.Fields(o.CustomerName); len(f) > 0 {
		name = f[0]
	}
	s.notifyCustomer(ctx, o.Phone, s.neg().Mensajes.PedidoConfirmadoTexto(name, o.ProductName))
	return o, nil
}

// Reject is the owner's "Rechazar" button. The customer is NOT messaged
// automatically: the owner decides what to tell them. The reason is required
// because the AI reads it to explain the situation when the customer asks.
func (s *Service) Reject(ctx context.Context, orderID int64, reason, by string) (store.Order, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return store.Order{}, errors.New("escribe el motivo del rechazo: la IA lo usa para explicarle al cliente qué pasó")
	}
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	if !o.Open() && o.Status != store.OrderApproved {
		s.mu.Unlock()
		return o, fmt.Errorf("el pedido #%d ya está en %s", o.ID, o.Status)
	}
	o.Status = store.OrderRejected
	o.RejectReason = reason
	o.Notes = strings.TrimSpace(o.Notes + "\nRechazado: " + reason)
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return o, err
	}
	_ = s.Store.ResolveOrderAlerts(ctx, o.ID)
	s.Store.Audit(ctx, o.Phone, by, "pedido_rechazado", reason)
	return o, nil
}

// Cancel handles requests that refer to a single order in the conversation.
func (s *Service) Cancel(ctx context.Context, phone, reason, by string) (store.Order, error) {
	return s.CancelOrder(ctx, phone, 0, reason, by)
}

// ErrCancellationReview means the request was recorded for the owner.
var ErrCancellationReview = errors.New("solicitud de cancelación pendiente de revisión")

func (s *Service) CancelOrder(ctx context.Context, phone string, orderID int64, reason, by string) (store.Order, error) {
	unlockDispatch := s.LockDispatch()
	defer unlockDispatch()
	s.mu.Lock()
	orders, err := s.Store.ConversationOrders(ctx, phone)
	if err != nil {
		s.mu.Unlock()
		return store.Order{}, err
	}
	var o store.Order
	for _, candidate := range orders {
		if orderID != 0 && candidate.ID != orderID {
			continue
		}
		switch candidate.Status {
		case store.OrderDraft, store.OrderPendingApprove, store.OrderAwaitPayment, store.OrderApproved,
			store.OrderInDropi, store.OrderInTransit, store.OrderIssue:
			if o.ID != 0 {
				s.mu.Unlock()
				return store.Order{}, errors.New("hay varios pedidos activos; pregunta cuál quiere cancelar y usa su pedido_id")
			}
			o = candidate
		case store.OrderCancelled:
			if orderID == candidate.ID {
				s.mu.Unlock()
				return candidate, nil
			}
		}
	}
	if o.ID == 0 {
		s.mu.Unlock()
		return o, errors.New("no hay pedido activo en este chat para cancelar")
	}
	if o.DropiOrderID != "" || o.TrackingNumber != "" || (!o.Open() && o.Status != store.OrderApproved) {
		status := "sin confirmar"
		if o.DropiOrderID != "" && s.Dropi != nil && !strings.HasPrefix(phone, "sim-") {
			if client, ok := s.Dropi().(interface {
				OrderStatus(context.Context, string) (string, error)
			}); ok {
				readCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				if current, err := client.OrderStatus(readCtx, o.DropiOrderID); err == nil {
					status = current
				}
				cancel()
			}
		}
		if status != "CANCELADO" {
			message := fmt.Sprintf("El cliente pidió cancelar el pedido #%d. Dropi: %s. Estado en Dropi: %s. Revisa si todavía se puede detener el envío.", o.ID, o.DropiOrderID, status)
			added, err := s.Store.AddOpenAlert(ctx, store.Alert{Phone: phone, OrderID: o.ID, Kind: store.AlertCancellation, Message: message})
			if err == nil && added {
				s.Store.Audit(ctx, phone, by, "cancelacion_solicitada", fmt.Sprintf("pedido %d: %s", o.ID, reason))
			}
			s.mu.Unlock()
			if err != nil {
				return o, err
			}
			if added && !strings.HasPrefix(phone, "sim-") {
				s.notifyOwner(ctx, message)
			}
			return o, ErrCancellationReview
		}
	}
	o.Status = store.OrderCancelled
	o.RejectReason = strings.TrimSpace(reason)
	o.Notes = strings.TrimSpace(o.Notes + "\nCancelado: " + reason)
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err == nil {
		_ = s.Store.ResolveOrderAlerts(ctx, o.ID)
		s.Store.Audit(ctx, phone, by, "pedido_cancelado", reason)
		_ = s.Store.SetStage(ctx, phone, "perdido")
		if o.AdvanceAmount > 0 && o.PaymentStatus == store.PayConfirmed {
			_, _ = s.Store.AddAlert(ctx, store.Alert{Phone: phone, OrderID: o.ID, Kind: store.AlertInfo,
				Message: fmt.Sprintf("Pedido #%d cancelado con anticipo confirmado. Revisa el pago con el cliente.", o.ID)})
		}
	}
	return o, err
}

// Dispatch records the Dropi order / tracking number and tells the customer.
func (s *Service) Dispatch(ctx context.Context, orderID int64, dropiID, tracking, carrier, by string) (store.Order, error) {
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	if o.Status != store.OrderApproved && o.Status != store.OrderInDropi {
		s.mu.Unlock()
		return o, fmt.Errorf("primero aprueba el pedido #%d (estado actual %s)", o.ID, o.Status)
	}
	if v := strings.TrimSpace(dropiID); v != "" {
		o.DropiOrderID = v
	}
	if v := strings.TrimSpace(carrier); v != "" {
		o.Carrier = v
	}
	newTracking := strings.TrimSpace(tracking)
	notify := newTracking != "" && newTracking != o.TrackingNumber
	if newTracking != "" {
		o.TrackingNumber = newTracking
	}
	o.Status = store.OrderInDropi
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err != nil {
		return o, err
	}
	s.Store.Audit(ctx, o.Phone, by, "pedido_en_dropi", fmt.Sprintf("dropi=%s guia=%s %s", o.DropiOrderID, o.TrackingNumber, o.Carrier))
	if notify {
		msg := fmt.Sprintf("📦 ¡Tu pedido ya salió! Va con *%s*, guía *%s*.", o.Carrier, o.TrackingNumber)
		if o.CODAmount > 0 {
			msg += fmt.Sprintf("\nRecuerda tener listos *$%s* para pagar al recibir 🙌", catalog.FormatCOP(o.CODAmount))
		}
		msg += "\nLa transportadora puede llamarte antes de llegar, mantén el celular a la mano 😊"
		s.notifyCustomer(ctx, o.Phone, msg)
	}
	return o, nil
}

// SetStatus moves an order to a post-dispatch status.
func (s *Service) SetStatus(ctx context.Context, orderID int64, status, by string) (store.Order, error) {
	allowed := map[string]bool{store.OrderInTransit: true, store.OrderDelivered: true, store.OrderIssue: true, store.OrderReturned: true, store.OrderCancelled: true}
	if !allowed[status] {
		return store.Order{}, fmt.Errorf("estado no permitido: %s", status)
	}
	s.mu.Lock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		s.mu.Unlock()
		return o, err
	}
	o.Status = status
	o, err = s.Store.SaveOrder(ctx, o)
	s.mu.Unlock()
	if err == nil {
		s.Store.Audit(ctx, o.Phone, by, "estado_pedido", status)
	}
	return o, err
}

// OwnerEdit applies the owner's edits to an open order. Zone and profit are
// recomputed so the approval card never shows stale numbers.
func (s *Service) OwnerEdit(ctx context.Context, orderID int64, in DraftInput, riskOverride string) (store.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := s.Store.GetOrder(ctx, orderID)
	if err != nil {
		return o, err
	}
	if !o.Open() {
		return o, fmt.Errorf("el pedido #%d ya no se puede editar (estado %s)", o.ID, o.Status)
	}
	product, _ := s.Catalog.Get(o.ProductSKU)
	if in.Quantity != 0 {
		total, err := s.VolumeQuote(ctx, o.Phone, product.SKU, in.Quantity, o.ID)
		if err != nil {
			return o, err
		}
		o.Units, o.Total, o.OfferID, o.OfferLabel = in.Quantity, total, volumeOffer, fmt.Sprintf("%d unidades", in.Quantity)
	} else if in.OfferID != "" {
		if offer, ok := product.Offer(in.OfferID); ok && !offer.Minimum {
			o.OfferID, o.OfferLabel, o.Units, o.Total = offer.ID, offer.Label, offer.Units, offer.Price
		}
	}
	set := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" {
			*dst = v
		}
	}
	set(&o.CustomerName, in.Name)
	set(&o.CustomerIDNumber, digits(in.IDNumber))
	set(&o.CustomerPhone, digits(in.Phone))
	set(&o.Department, in.Department)
	set(&o.City, in.City)
	set(&o.Neighborhood, in.Neighborhood)
	set(&o.Address, in.Address)
	set(&o.AddressRefs, in.References)
	if v := strings.TrimSpace(in.Email); v != "" {
		if !ValidEmail(v) {
			return o, fmt.Errorf("el correo %q no parece válido", v)
		}
		o.Email = v
	}
	set(&o.Notes, in.Notes)
	if o.Department != "" && o.City != "" && o.Total > 0 {
		d := s.Zones.Decide(rules.Destination{Department: o.Department, City: o.City, Neighborhood: o.Neighborhood}, o.Total)
		if riskOverride != "" && rules.ValidRisk(riskOverride) && riskOverride != d.Risk {
			p := s.Zones.PolicyFor(riskOverride)
			d.Risk, d.Policy = riskOverride, p.Pago
			d.AdvanceAmount, d.CODAmount = rules.Advance(p, o.Total)
			d.Reason = "ajustado manualmente por el dueño"
		}
		s.applyZone(ctx, &o, d, product)
		if o.Status == store.OrderPendingApprove && o.AdvanceAmount > 0 && o.PaymentStatus != store.PayConfirmed {
			o.Status = store.OrderAwaitPayment
			o.PaymentStatus = store.PayPending
			if o.PaymentRef == "" {
				o.PaymentRef = fmt.Sprintf("PED%d-%04d", o.ID, s.now().Unix()%10000)
			}
		}
	}
	if o.AutoApprovalSince != nil {
		// An owner edit returns the order to manual review.
		o.AutoApprovalSince = nil
	}
	o, err = s.Store.SaveOrder(ctx, o)
	if err == nil {
		s.Store.Audit(ctx, o.Phone, "dueno", "pedido_editado", fmt.Sprintf("pedido %d", o.ID))
	}
	return o, err
}

// FlagStalePayments raises an alert for orders waiting for payment too long.
func (s *Service) FlagStalePayments(ctx context.Context) {
	orders, err := s.Store.ListOrders(ctx, store.OrderAwaitPayment)
	if err != nil {
		return
	}
	limit := time.Duration(s.neg().Pagos.HorasParaPagar) * time.Hour
	for _, o := range orders {
		if o.ConfirmedAt == nil || s.now().Sub(*o.ConfirmedAt) < limit || strings.Contains(o.Notes, "[recordatorio-pago]") {
			continue
		}
		o.Notes = strings.TrimSpace(o.Notes + "\n[recordatorio-pago]")
		if _, err := s.Store.SaveOrder(ctx, o); err != nil {
			continue
		}
		_, _ = s.Store.AddAlert(ctx, store.Alert{Phone: o.Phone, OrderID: o.ID, Kind: store.AlertInfo,
			Message: fmt.Sprintf("El pedido #%d lleva más de %d h esperando el anticipo. Escríbele al cliente o cancélalo.", o.ID, s.neg().Pagos.HorasParaPagar)})
	}
}

func (s *Service) notifyCustomer(ctx context.Context, phone, text string) {
	if s.Notifier != nil {
		if err := s.Notifier.NotifyCustomer(ctx, phone, text); err != nil {
			s.Store.Audit(ctx, phone, "sistema", "error_notificacion", err.Error())
		}
	}
}

func (s *Service) notifyOwner(ctx context.Context, text string) {
	if s.Notifier != nil {
		s.Notifier.NotifyOwner(ctx, text)
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

var nonDigit = regexp.MustCompile(`\D`)

func digits(s string) string { return nonDigit.ReplaceAllString(s, "") }

// NormalizeCOPhone returns a 10-digit Colombian mobile number.
func NormalizeCOPhone(s string) (string, bool) {
	d := digits(s)
	if len(d) == 12 && strings.HasPrefix(d, "57") {
		d = d[2:]
	}
	return d, len(d) == 10 && strings.HasPrefix(d, "3")
}

var hasDigit = regexp.MustCompile(`\d`)

func looksLikeAddress(a string) bool {
	l := strings.ToLower(a)
	return hasDigit.MatchString(a) || strings.Contains(l, "vereda") || strings.Contains(l, "finca") || strings.Contains(l, "corregimiento")
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	for i, w := range words {
		r := []rune(w)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// inFlight returns the customer's latest order if it was already approved and
// has not been delivered or closed yet.
func (s *Service) inFlight(ctx context.Context, phone string) (store.Order, bool) {
	orders, err := s.Store.ConversationOrders(ctx, phone)
	if err != nil || len(orders) == 0 {
		return store.Order{}, false
	}
	switch o := orders[0]; o.Status {
	case store.OrderApproved, store.OrderInDropi, store.OrderInTransit, store.OrderIssue:
		return o, true
	}
	return store.Order{}, false
}

// StatusNote explains, in plain words for the AI, where an order is and what
// may (not) be promised about it.
func StatusNote(o store.Order) string {
	g := ""
	if o.TrackingNumber != "" {
		g = fmt.Sprintf(" Guía %s (%s).", o.TrackingNumber, o.Carrier)
	}
	switch o.Status {
	case store.OrderPendingApprove:
		return "Está confirmado y en revisión del equipo; todavía no tiene guía."
	case store.OrderAwaitPayment:
		return "Está esperando el pago del anticipo."
	case store.OrderApproved:
		return "Ya fue aprobado y se está preparando el despacho; la guía todavía no existe y se le enviará automáticamente por este chat apenas el equipo la registre. No digas que ya la pediste ni inventes tiempos." + g
	case store.OrderInDropi:
		return "Ya se registró con la transportadora." + g + " La guía le llega por este chat."
	case store.OrderInTransit:
		return "Va en camino." + g
	case store.OrderIssue:
		return "Tiene una novedad con la transportadora; usa escalar_a_humano para que el dueño lo resuelva." + g
	case store.OrderDelivered:
		return "Ya fue entregado."
	case store.OrderRejected:
		return "El equipo NO aprobó este pedido: NO se va a enviar, no existe guía ni está en camino." + reasonNote(o) +
			" Si el cliente pregunta, explícale con honestidad y tacto qué pasó usando ese motivo (sin inventar otros y sin culparlo); no digas que va en camino ni que espere la guía. Si el motivo se puede corregir (por ejemplo un dato o la zona), ofrécele intentarlo de nuevo; si no, escala con escalar_a_humano."
	case store.OrderCancelled:
		return "Este pedido fue cancelado." + reasonNote(o) +
			" Si el cliente pregunta, dile que está cancelado y por qué; no digas que va en camino. Si quiere comprar de nuevo, toma sus datos otra vez."
	}
	return ""
}

func reasonNote(o store.Order) string {
	if r := strings.TrimSpace(o.RejectReason); r != "" {
		return " Motivo anotado por el equipo: " + r + "."
	}
	return " El equipo no anotó un motivo: no lo inventes y usa escalar_a_humano para que el dueño le explique."
}

// Closed reports an order that ended without being shipped.
func Closed(o store.Order) bool {
	return o.Status == store.OrderRejected || o.Status == store.OrderCancelled
}

var (
	arrobaRe = regexp.MustCompile(`(?i)\s*(\(arroba\)|arroba|\(at\)|\[at\])\s*`)
	// Common typos of popular mail providers.
	domainFixes = map[string]string{
		"gmial.com": "gmail.com", "gmai.com": "gmail.com", "gamil.com": "gmail.com", "gmail.co": "gmail.com",
		"gmail.con": "gmail.com", "gmail.cm": "gmail.com", "gmaill.com": "gmail.com", "gmil.com": "gmail.com",
		"gmail.comm": "gmail.com", "gnail.com": "gmail.com", "hotmial.com": "hotmail.com", "hotmai.com": "hotmail.com",
		"hotmail.con": "hotmail.com", "hotmal.com": "hotmail.com", "hotmail.co": "hotmail.com", "outlok.com": "outlook.com",
		"outlook.con": "outlook.com", "yahooo.com": "yahoo.com", "yaho.com": "yahoo.com", "yahoo.con": "yahoo.com",
		"icloud.con": "icloud.com", "iclod.com": "icloud.com",
	}
	knownDomains = []string{"gmail.com", "hotmail.com", "outlook.com", "yahoo.com", "icloud.com", "yahoo.es", "hotmail.es"}
)

// EmailProblem checks an email typed in a chat. bad=true means "do not store
// it as is"; suggestion (when not empty) is a likely intended address that the
// seller must confirm with the customer. Handles "arroba" written out, missing
// "@" before a known provider, and typos like gmial.com / .con.
func EmailProblem(v string) (suggestion string, bad bool) {
	orig := strings.TrimSpace(v)
	s := strings.ToLower(orig)
	s = strings.Trim(s, " .,;:¡!¿?\"'")
	s = arrobaRe.ReplaceAllString(s, "@")
	s = strings.ReplaceAll(s, " ", "")
	if !strings.Contains(s, "@") {
		for _, d := range knownDomains {
			if strings.HasSuffix(s, d) && len(s) > len(d) {
				s = s[:len(s)-len(d)] + "@" + d
				break
			}
		}
	}
	if at := strings.LastIndex(s, "@"); at > 0 {
		local, dom := s[:at], s[at+1:]
		if fix, ok := domainFixes[dom]; ok {
			dom = fix
		}
		// "samuelarrob@gmail.com": the word "arroba" got cut in the middle.
		local = strings.TrimSuffix(strings.TrimSuffix(local, "arroba"), "arrob")
		s = local + "@" + dom
	}
	if !ValidEmail(s) {
		return "", true
	}
	if !strings.EqualFold(s, orig) {
		return s, true
	}
	return "", false
}
