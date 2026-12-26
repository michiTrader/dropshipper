package convo

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var stopFollowup = regexp.MustCompile(`(?i)\b(?:no (?:me (?:interesa|escribas?|contactes?|mandes?|env[ií]es?)|gracias|quiero|voy a comprar|estoy interesad[oa])|d[eé]jame en paz|cancelar suscripci[oó]n|dame de baja|stop)\b`)
var closeFollowup = regexp.MustCompile(`(?i)^(?:no|gracias|muchas gracias|te aviso|yo te aviso|hasta luego|ya compr[eé])$`)
var privacyFollowup = regexp.MustCompile(`(?i)\b(?:estafa|desconf[ií]o|no conf[ií]o|no me da confianza|no (?:doy|paso|comparto|env[ií]o)\b.{0,40}\b(?:datos|informaci[oó]n|correo|tel[eé]fono|direcci[oó]n))\b`)
var salesFollowup = regexp.MustCompile(`(?i)\b(?:precio|cu[aá]nto|oferta|comprar|pedido|quiero|necesito|producto|interesa|env[ií]o|entrega|stock|disponible|pago|medidas?|tama[ñn]o|video|foto)\b`)

func (e *Engine) runFollowups(ctx context.Context) {
	cfg := e.neg().Conversacion
	if e.Manual() || !cfg.SeguimientoActivo || cfg.SeguimientoDesde.IsZero() || cfg.SeguimientoMinutos < 1 || !e.waReady() {
		return
	}
	now := time.Now()
	if !cfg.WithinSeguimientoHours(now) {
		return
	}
	list, err := e.Store.DueFollowups(ctx, now.Add(-time.Duration(cfg.SeguimientoMinutos)*time.Minute), cfg.SeguimientoDesde, now.Add(-24*time.Hour))
	if err != nil {
		e.Log.Printf("buscar seguimientos: %v", err)
		return
	}
	for _, f := range list {
		if ctx.Err() != nil {
			return
		}
		e.sendFollowup(ctx, f)
	}
}

func (e *Engine) sendFollowup(ctx context.Context, f store.Followup) {
	gate := e.lockFor("\x00" + f.Phone)
	gate.Lock()
	defer gate.Unlock()
	cfg := e.neg().Conversacion
	if e.Manual() || !cfg.SeguimientoActivo || cfg.SeguimientoDesde.IsZero() || cfg.SeguimientoMinutos < 1 || !e.waReady() {
		return
	}
	history, err := e.Store.RecentMessagesThrough(ctx, f.Phone, 40, f.ReplyID)
	if err != nil {
		return
	}
	interested := false
	for _, m := range history {
		if m.Sender != store.SenderCustomer {
			continue
		}
		text := strings.TrimSpace(m.Body + " " + m.Transcript)
		if stopFollowup.MatchString(text) || (m.ID == f.InboundID && (privacyFollowup.MatchString(text) || closeFollowup.MatchString(strings.Trim(text, " .,¡!¿?")))) {
			return
		}
		if m.ID == f.InboundID && (m.AdSKU != "" || salesFollowup.MatchString(text)) {
			interested = true
		}
	}
	if !interested {
		return
	}
	body := cfg.SeguimientoCuerpo()
	now := time.Now()
	if !cfg.WithinSeguimientoHours(now) {
		return
	}
	id, err := e.Store.ClaimFollowup(ctx, f, body, now, now.Add(-time.Duration(cfg.SeguimientoMinutos)*time.Minute), cfg.SeguimientoDesde, now.Add(-24*time.Hour))
	if err != nil || id == 0 {
		return
	}
	sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	waID, sendErr := e.WA.SendText(sendCtx, f.Phone, body)
	status := "enviado"
	if sendErr != nil {
		status = "fallido"
		e.Log.Printf("seguimiento %d: %v", id, sendErr)
	}
	if err := e.Store.SetMessageWAID(context.WithoutCancel(ctx), id, waID, status); err != nil {
		e.Log.Printf("guardar estado de seguimiento %d: %v", id, err)
	}
	e.Events.Publish(Event{Type: "mensaje", Phone: f.Phone, ID: id})
}
