// Package convo is the conversation engine: it receives every inbound
// message (WhatsApp webhook or the simulator), stores it, decides whether the
// AI should answer, and delivers the answer bubble by bubble.
//
// Rules it enforces, so no channel can skip them:
//   - Customers often send 3 short messages in a row; the engine waits a few
//     seconds after the last one and answers them together (debounce).
//   - One answer at a time per customer (no crossed replies). A message that
//     arrives while an answer is being prepared cancels that work and the next
//     reply covers every pending message.
//   - "Yo tomo": when the AI is paused for a chat, inbound messages are stored
//     and shown to the owner, and the AI stays silent.
//   - An image received while an order waits for its advance is registered as
//     a payment receipt for the owner to verify.
package convo

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/agent"
	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/sales"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// Sender delivers messages to real WhatsApp users. Nil = simulator only.
type Sender interface {
	SendText(ctx context.Context, to, text string) (waID string, err error)
	MarkRead(ctx context.Context, waID string, typing bool) error
}

// Responder is the AI agent (agent.Seller in production, a fake in tests).
type Responder interface {
	RespondThrough(ctx context.Context, phone string, throughID int64) (agent.Reply, error)
}

// Inbound is one message from a customer.
type Inbound struct {
	AdSKU      string
	Phone      string
	Name       string
	Kind       string // text, image, audio, video, document, sticker, location
	Text       string
	MediaPath  string
	WAID       string
	Simulated  bool
	At         time.Time
	ReviewOnly bool
	// QuotedWAID is the WhatsApp id of the message the customer replied to;
	// QuotedText is its preview when the channel provides it (WhatsApp Web).
	QuotedWAID string
	QuotedText string
}

// Engine wires storage, the agent, the sales service and the channels.
type Engine struct {
	Store   *store.Store
	Agent   Responder
	Sales   *sales.Service
	WA      Sender
	Negocio *config.Live
	Events  *Broker
	Log     *log.Logger

	// Debounce and BubblePause override the live business settings (tests).
	// Zero = use the settings; BubblePause < 0 disables the pause.
	Debounce    time.Duration
	BubblePause time.Duration
	ReplyWindow func() time.Duration // zero or nil means no channel-specific deadline
	// ManualOnly is the startup guard of the connected private pilot. While it
	// is set the panel cannot switch to automatic replies.
	ManualOnly bool

	mu     sync.Mutex
	timers map[string]replyTimer
	locks  map[string]*sync.Mutex
	// active tracks the answer being generated for a chat so a newer customer
	// message can cancel it and have every pending message answered together.
	active map[string]*activeReply
	wg     sync.WaitGroup
	closed bool
}

type activeReply struct {
	throughID  int64
	cancel     context.CancelFunc
	superseded bool
}

// NewEngine builds an engine with its own event broker.
func NewEngine(st *store.Store, ag Responder, sv *sales.Service, wa Sender, neg *config.Live, lg *log.Logger) *Engine {
	if lg == nil {
		lg = log.Default()
	}
	return &Engine{
		Store: st, Agent: ag, Sales: sv, WA: wa, Negocio: neg, Events: NewBroker(), Log: lg,
		timers: map[string]replyTimer{}, locks: map[string]*sync.Mutex{},
		active: map[string]*activeReply{},
	}
}

func (e *Engine) neg() config.Negocio {
	if e.Negocio == nil {
		return config.DefaultNegocio()
	}
	return e.Negocio.Get()
}

// Manual reports whether real chats must be answered by the owner. The startup
// guard always wins; otherwise the owner chooses the mode in Ajustes and it
// applies immediately, without restarting.
func (e *Engine) Manual() bool {
	return e.ManualOnly || e.neg().Conversacion.ModoManualAsistido
}

func (e *Engine) debounce() time.Duration {
	if e.Debounce != 0 {
		if e.Debounce < 0 {
			return 0
		}
		return e.Debounce
	}
	return e.neg().Conversacion.AgruparDuration()
}

var moreMessages = regexp.MustCompile(`(?i)^(?:(?:ya|ahora|ahorita|enseguida) (?:te )?(?:mando|env[ií]o|paso|escribo)|(?:un|dame un) (?:momento|segundo|minuto)|(?:esp[eé]rame|espera)(?:\s|[.,!]|$))`)
var orderDataFragment = regexp.MustCompile(`(?i)^(?:(?:mi (?:nombre|correo|direcci[oó]n|tel[eé]fono|celular) (?:es|queda))\b|(?:nombre|correo|direcci[oó]n|tel[eé]fono|celular)\s*:|[^\s@]+@[^\s@]+\.[^\s@]+[.!]?$)`)
var dataRequest = regexp.MustCompile(`(?i)\b(?:nombre(?: completo)?|apellidos?|correo|direcci[oó]n|tel[eé]fono|celular|barrio|municipio|departamento)\b`)

func (e *Engine) inboundDelay(ctx context.Context, contact store.Contact, text string) time.Duration {
	base := e.debounce()
	if e.Debounce != 0 {
		return base
	}
	wait := time.Duration(e.neg().Conversacion.EsperaMensajesSeparadosSeg) * time.Second
	if wait <= base {
		return base
	}
	text = strings.TrimLeft(strings.TrimSpace(text), "¡¿")
	if contact.Stage == "datos" || moreMessages.MatchString(text) || orderDataFragment.MatchString(text) {
		return wait
	}
	// The customer may send just a name or street without a label, before
	// the first draft has even been created. Look at what we last asked.
	history, err := e.Store.RecentMessages(ctx, contact.Phone, 12)
	if err == nil {
		var fields int
		seenOutbound := false
		for i := len(history) - 1; i >= 0; i-- {
			m := history[i]
			if time.Since(m.CreatedAt) > 30*time.Minute {
				break
			}
			if m.Direction != store.DirOut {
				if seenOutbound {
					break
				}
				continue
			}
			if m.Sender != store.SenderAI {
				break
			}
			seenOutbound = true
			fields += len(dataRequest.FindAllString(m.Body, -1))
			if fields >= 2 {
				return wait
			}
		}
	}
	return base
}

func (e *Engine) bubblePause() time.Duration {
	if e.BubblePause != 0 {
		if e.BubblePause < 0 {
			return 0
		}
		return e.BubblePause
	}
	return time.Duration(e.neg().Conversacion.PausaEntreMensajesMs) * time.Millisecond
}

// waReady reports whether WhatsApp can send right now. The sender may be a
// hub whose credentials change while the Motor runs.
func (e *Engine) waReady() bool {
	if e.WA == nil {
		return false
	}
	if a, ok := e.WA.(interface{ Available() bool }); ok {
		return a.Available()
	}
	return true
}

// HandleInbound stores a customer message and schedules the AI answer.
func (e *Engine) HandleInbound(ctx context.Context, in Inbound) error {
	if in.Phone == "" {
		return errors.New("mensaje sin teléfono")
	}
	if in.Kind == "" {
		in.Kind = "text"
	}
	if _, err := e.Store.EnsureContact(ctx, in.Phone, in.Name, in.Simulated); err != nil {
		return err
	}
	status := ""
	if in.ReviewOnly {
		status = store.MsgLate
	} else if !in.At.IsZero() && !in.Simulated {
		latest, err := e.Store.LatestAnswerAt(ctx, in.Phone)
		if err != nil {
			return err
		}
		// A fragment received after an answer, but written before the already
		// answered turn, belongs to the old turn even if only seconds apart.
		if latest.Sub(in.At) > LateAfter || (!latest.IsZero() && !in.At.After(latest) && time.Since(in.At) > LateAfter) {
			status = store.MsgLate
		}
	}
	quotedID, quotedText, quotedFrom := e.resolveQuote(ctx, in.QuotedWAID, in.QuotedText)
	msg, err := e.Store.AddMessage(ctx, store.Message{
		Phone: in.Phone, Direction: store.DirIn, Sender: store.SenderCustomer,
		Kind: in.Kind, Body: in.Text, MediaPath: in.MediaPath, WAID: in.WAID, CreatedAt: in.At, Status: status, AdSKU: in.AdSKU,
		QuotedID: quotedID, QuotedText: quotedText, QuotedFrom: quotedFrom,
	})
	if errors.Is(err, store.ErrDuplicate) {
		return nil // Meta retried the webhook: already handled.
	}
	if err != nil {
		return err
	}
	e.Events.Publish(Event{Type: "mensaje", Phone: in.Phone, ID: msg.ID})
	if status == store.MsgLate {
		if in.ReviewOnly {
			added, _ := e.Store.AddOpenAlert(ctx, store.Alert{Phone: in.Phone, Kind: store.AlertRecovered,
				Message: "WhatsApp Web recuperó mensajes de hace más de seis horas. Abre el chat para revisarlos y responder."})
			if added {
				e.Events.Publish(Event{Type: "alerta", Phone: in.Phone})
			}
			return nil
		}
		// WhatsApp delivered it long after it was written (the Motor was off
		// or offline) and the chat has moved on: answering now would be an
		// out-of-the-blue reply. The owner sees it and decides.
		e.Store.Audit(ctx, in.Phone, "sistema", "mensaje_tardio",
			"Llegó tarde (escrito "+in.At.Local().Format("02/01 15:04")+"); la IA no lo respondió porque la conversación ya avanzó.")
		_, _ = e.Store.AddAlert(ctx, store.Alert{Phone: in.Phone, Kind: store.AlertInfo,
			Message: "Un mensaje del cliente llegó tarde (lo escribió el " + in.At.Local().Format("02/01 15:04") + ", con el Motor apagado). La IA no lo respondió porque la conversación ya siguió; revísalo."})
		e.Events.Publish(Event{Type: "alerta", Phone: in.Phone})
		return nil
	}

	if in.Kind == "image" || in.Kind == "document" {
		if o, ok, err := e.Sales.RegisterProof(ctx, in.Phone, in.MediaPath); err != nil {
			e.Log.Printf("comprobante %s: %v", in.Phone, err)
		} else if ok {
			e.Events.Publish(Event{Type: "pedido", Phone: in.Phone, ID: o.ID})
		}
	}

	contact, err := e.Store.GetContact(ctx, in.Phone)
	if err != nil {
		return err
	}
	if contact.Archived {
		// A customer writing again brings the chat back to the inbox so the
		// archived ones never hide a live conversation.
		if err := e.Store.SetArchived(ctx, in.Phone, false); err == nil {
			contact.Archived = false
			e.Events.Publish(Event{Type: "contacto", Phone: in.Phone})
		}
	}
	if contact.AIPaused || (e.Manual() && !contact.Simulated) {
		e.Events.Publish(Event{Type: "alerta", Phone: in.Phone})
		return nil
	}
	// If the AI is still preparing the answer to an older message, cancel that
	// work now: the answer will be built again with this new message included.
	e.cancelForNewMessage(in.Phone, msg.ID)
	e.schedule(in.Phone, e.inboundDelay(ctx, contact, in.Text), true)
	return nil
}

// cancelForNewMessage supersedes the answer being generated for an older turn
// when a newer customer message arrives.
func (e *Engine) cancelForNewMessage(phone string, newerID int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.active[phone]
	if a != nil && a.throughID < newerID && !a.superseded {
		a.superseded = true
		a.cancel()
	}
}

// finishActive removes the generation marker and reports whether a newer
// message superseded it while it was being prepared.
func (e *Engine) finishActive(phone string, a *activeReply) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active[phone] == a {
		delete(e.active, phone)
	}
	return a.superseded
}

// RecordSynced stores messages already present on a linked business app or
// received through historical sync. It never sends a WhatsApp message.
func (e *Engine) RecordSynced(ctx context.Context, in Inbound, outgoing, historical bool) error {
	if in.Phone == "" || in.WAID == "" {
		return errors.New("mensaje sincronizado sin identificador")
	}
	c, err := e.Store.EnsureContact(ctx, in.Phone, in.Name, false)
	if err != nil {
		return err
	}
	direction, sender, status := store.DirIn, store.SenderCustomer, store.MsgLate
	if outgoing {
		direction, sender, status = store.DirOut, store.SenderOwner, "sent"
		if historical || in.At.IsZero() || (c.LastInboundAt != nil && in.At.Before(*c.LastInboundAt)) {
			status = "historial"
		}
	}
	m, err := e.Store.AddMessage(ctx, store.Message{Phone: in.Phone, Direction: direction, Sender: sender, Kind: in.Kind, Body: in.Text, MediaPath: in.MediaPath, WAID: in.WAID, CreatedAt: in.At, Status: status, AdSKU: in.AdSKU})
	if errors.Is(err, store.ErrDuplicate) {
		return nil
	}
	if err != nil {
		return err
	}
	e.Events.Publish(Event{Type: "mensaje", Phone: in.Phone, ID: m.ID})
	return nil
}

// LateAfter is the tolerance for comparing a delayed message with an answer
// already sent in the same chat.
const LateAfter = 45 * time.Second

// RunPendingReplies resumes unanswered WhatsApp conversations after a restart
// and gives transient AI or delivery errors another chance.
func (e *Engine) RunPendingReplies(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		e.resumePendingReplies(ctx)
		e.runFollowups(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (e *Engine) resumePendingReplies(ctx context.Context) {
	if e.Manual() || !e.waReady() {
		return
	}
	pending, err := e.Store.PendingWhatsAppReplies(ctx)
	if err != nil {
		e.Log.Printf("buscar chats pendientes: %v", err)
		return
	}
	for _, p := range pending {
		if !e.replyWindowClosed(p.CreatedAt) {
			e.schedulePending(ctx, p)
		}
	}
}

func (e *Engine) schedulePending(ctx context.Context, p store.PendingReply) {
	contact, err := e.Store.GetContact(ctx, p.Phone)
	if err != nil {
		return
	}
	message, err := e.Store.GetMessage(ctx, p.ID)
	if err != nil {
		return
	}
	delay := e.inboundDelay(ctx, contact, message.Body)
	if e.Debounce == 0 {
		delay = max(0, delay-time.Since(p.CreatedAt))
	}
	e.schedule(p.Phone, delay, false)
}

func (e *Engine) replyWindowClosed(at time.Time) bool {
	if e.ReplyWindow == nil {
		return false
	}
	window := e.ReplyWindow()
	return window > 0 && time.Since(at) >= window
}

type replyTimer struct {
	timer *time.Timer
	delay time.Duration
}

// schedule (re)starts the debounce timer of a phone.
func (e *Engine) schedule(phone string, delay time.Duration, reset bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	if t, ok := e.timers[phone]; ok {
		if !reset {
			return
		}
		t.timer.Stop()
		delay = max(delay, t.delay)
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		e.mu.Lock()
		if e.timers[phone].timer != timer {
			e.mu.Unlock()
			return
		}
		delete(e.timers, phone)
		if e.closed {
			e.mu.Unlock()
			return
		}
		e.wg.Add(1)
		e.mu.Unlock()
		defer e.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		e.reply(ctx, phone, true)
	})
	e.timers[phone] = replyTimer{timer: timer, delay: delay}
}

func (e *Engine) lockFor(phone string) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	l, ok := e.locks[phone]
	if !ok {
		l = &sync.Mutex{}
		e.locks[phone] = l
	}
	return l
}

// Reply runs the agent for a phone and delivers its answer. Exported so the
// panel can force an answer ("Responder ahora") after resuming the AI.
func (e *Engine) Reply(ctx context.Context, phone string) {
	e.reply(ctx, phone, false)
}

func (e *Engine) reply(ctx context.Context, phone string, scheduled bool) {
	l := e.lockFor(phone)
	l.Lock()
	defer l.Unlock()

	contact, err := e.Store.GetContact(ctx, phone)
	if err != nil || contact.AIPaused || (e.Manual() && !contact.Simulated) {
		return
	}
	pending, err := e.Store.PendingReply(ctx, phone)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			e.Log.Printf("buscar respuesta pendiente %s: %v", phone, err)
		}
		return
	}
	if scheduled {
		e.mu.Lock()
		_, waiting := e.timers[phone]
		e.mu.Unlock()
		if waiting {
			return
		}
	}
	if !contact.Simulated && (!e.waReady() || e.replyWindowClosed(pending.CreatedAt)) {
		return
	}
	e.Events.Publish(Event{Type: "escribiendo", Phone: phone})
	// Whatever happens below (answer, error, panic), the panel must stop
	// showing "escribiendo...".
	defer e.Events.Publish(Event{Type: "listo", Phone: phone})

	genCtx, genCancel := context.WithCancel(ctx)
	defer genCancel()
	gen := &activeReply{throughID: pending.ID, cancel: genCancel}
	e.mu.Lock()
	e.active[phone] = gen
	e.mu.Unlock()
	reply, err := e.Agent.RespondThrough(genCtx, phone, pending.ID)
	superseded := e.finishActive(phone, gen)
	if err != nil {
		if superseded {
			// A newer message arrived while the AI was answering: drop this
			// answer silently so the scheduled reply covers every pending
			// message. System instructions already produced by a committed
			// tool (for example payment details after confirming an order)
			// must still reach the customer.
			for _, b := range reply.After {
				if err := e.deliverAutomatic(ctx, contact, store.SenderSystem, b, pending.ID, false); err != nil {
					break
				}
			}
			return
		}
		e.Log.Printf("agente %s: %v", phone, err)
		e.Store.Audit(ctx, phone, "sistema", "error_ia", err.Error())
		msg := "La IA no pudo responder: " + llm.Friendly(err) + " Responde tú este chat mientras tanto."
		if errors.Is(err, llm.ErrNoAPIKey) {
			msg = "La IA no está configurada (falta el proveedor o su API key en Conexiones). Responde tú este chat."
		}
		_, _ = e.Store.AddAlert(ctx, store.Alert{Phone: phone, Kind: store.AlertError, Message: msg})
		e.Events.Publish(Event{Type: "alerta", Phone: phone})
		return
	}
	if current, err := e.Store.GetContact(ctx, phone); err != nil || (current.AIPaused && !reply.Escalated) {
		return
	}
	// If another fragment arrived while composing a plain reply, let the
	// pending timer group it into the next answer. Tool side effects and
	// escalation confirmations must still be reported.
	if len(reply.ToolCalls) == 0 && len(reply.After) == 0 && !reply.Escalated && reply.Media == nil {
		if latest, err := e.Store.PendingReply(ctx, phone); errors.Is(err, store.ErrNotFound) {
			return // a reply sent from the business app already covered the turn
		} else if err == nil && latest.ID != pending.ID {
			e.schedulePending(ctx, latest)
			return
		}
	}
	if reply.Usage.TotalTokens > 0 {
		e.Store.Audit(ctx, phone, "ia", "tokens", fmt.Sprintf("entrada=%d salida=%d herramientas=%s",
			reply.Usage.PromptTokens, reply.Usage.CompletionTokens, strings.Join(reply.ToolCalls, ",")))
	}
	sent := false
	defer func() {
		if sent && !contact.Simulated && pending.WAID != "" {
			if err := e.WA.MarkRead(ctx, pending.WAID, false); err != nil {
				e.Log.Printf("marcar leído %s: %v", phone, err)
			}
		}
	}()
	if reply.Media != nil && !reply.Escalated {
		if e.deliverProductAttachment(ctx, contact, pending.ID, *reply.Media) {
			sent = true
		} else {
			// The customer must never read about an internal file failure. The
			// answer keeps only what does not promise a file, and the owner gets
			// an alert to send it by hand.
			_, _ = e.Store.AddAlert(ctx, store.Alert{Phone: phone, Kind: store.AlertError,
				Message: "No se pudo enviar el archivo del producto a este chat. Revísalo y envíalo tú."})
			e.Events.Publish(Event{Type: "alerta", Phone: phone})
		}
	}
	for i, b := range reply.Bubbles {
		if i > 0 {
			e.pause(ctx, b)
		}
		if err := e.deliverAutomatic(ctx, contact, store.SenderAI, b, pending.ID, reply.Escalated); err != nil {
			return
		}
		sent = true
	}
	for _, b := range reply.After {
		e.pause(ctx, b)
		if err := e.deliverAutomatic(ctx, contact, store.SenderSystem, b, pending.ID, reply.Escalated); err != nil {
			return
		}
		sent = true
	}
	if reply.Escalated {
		e.Events.Publish(Event{Type: "alerta", Phone: phone})
		e.Events.Publish(Event{Type: "contacto", Phone: phone})
	}
}

// pause waits a human-like time before a bubble (longer text, longer pause).
func (e *Engine) pause(ctx context.Context, text string) {
	d := e.bubblePause()
	if d <= 0 {
		return
	}
	extra := time.Duration(len([]rune(text))) * 15 * time.Millisecond
	if extra > 2*time.Second {
		extra = 2 * time.Second
	}
	t := time.NewTimer(d + extra)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// deliver stores an outbound message and sends it over WhatsApp when the
// contact is real.
func (e *Engine) deliver(ctx context.Context, c store.Contact, sender, text string, replyToID int64) error {
	m, err := e.Store.AddMessage(ctx, store.Message{
		Phone: c.Phone, Direction: store.DirOut, Sender: sender, Body: text, ReplyToID: replyToID, Status: "pendiente_envio",
	})
	if err != nil {
		return err
	}
	defer e.Events.Publish(Event{Type: "mensaje", Phone: c.Phone, ID: m.ID})
	if c.Simulated {
		return e.Store.SetMessageWAID(ctx, m.ID, "", "simulado")
	}
	if !e.waReady() {
		_ = e.Store.SetMessageWAID(ctx, m.ID, "", "sin_whatsapp")
		return errors.New("WhatsApp no está configurado")
	}
	waID, err := e.WA.SendText(ctx, c.Phone, text)
	if err != nil {
		_ = e.Store.SetMessageWAID(ctx, m.ID, "", "fallido")
		e.Store.Audit(ctx, c.Phone, "sistema", "error_envio_whatsapp", err.Error())
		_, _ = e.Store.AddAlert(ctx, store.Alert{Phone: c.Phone, Kind: store.AlertError,
			Message: "No se pudo enviar un mensaje por WhatsApp: " + err.Error()})
		return err
	}
	return e.Store.SetMessageWAID(ctx, m.ID, waID, "enviado")
}

// OwnerSend sends a message written by the owner from the panel. Writing in a
// chat implies "Yo tomo": the AI is paused so it does not talk over the owner.
func (e *Engine) OwnerSend(ctx context.Context, phone, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("mensaje vacío")
	}
	c, err := e.Store.GetContact(ctx, phone)
	if err != nil {
		return err
	}
	if !c.AIPaused {
		if err := e.SetPaused(ctx, phone, true); err != nil {
			return err
		}
	}
	e.Store.Audit(ctx, phone, "dueno", "mensaje_manual", text)
	return e.deliver(ctx, c, store.SenderOwner, text, 0)
}

// SetPaused pauses ("Yo tomo") or resumes the AI for a chat.
func (e *Engine) SetPaused(ctx context.Context, phone string, paused bool) error {
	if e.Manual() && !paused {
		c, err := e.Store.GetContact(ctx, phone)
		if err != nil {
			return err
		}
		if !c.Simulated {
			return errors.New("El piloto está en modo manual asistido; aprueba cada mensaje desde el chat.")
		}
	}
	gate := e.lockFor("\x00" + phone)
	gate.Lock()
	defer gate.Unlock()
	if err := e.Store.SetAIPaused(ctx, phone, paused); err != nil {
		return err
	}
	if paused {
		e.mu.Lock()
		if t, ok := e.timers[phone]; ok {
			t.timer.Stop()
			delete(e.timers, phone)
		}
		e.mu.Unlock()
		e.Store.Audit(ctx, phone, "dueno", "yo_tomo", "IA pausada")
	} else {
		_ = e.Store.ResolvePhoneAlerts(ctx, phone, store.AlertEscalation)
		e.Store.Audit(ctx, phone, "dueno", "ia_reanudada", "")
		if pending, err := e.Store.PendingReply(ctx, phone); err == nil {
			e.schedulePending(ctx, pending)
		}
	}
	e.Events.Publish(Event{Type: "contacto", Phone: phone})
	return nil
}

// ResumeRealChats hands every paused real chat back to the AI. It runs when
// the owner switches to automatic replies, so no chat stays silently waiting
// for a draft. It never answers an old conversation out of the blue: pending
// replies are picked up by the regular sweep, which respects the reply window.
// It returns how many chats were resumed.
func (e *Engine) ResumeRealChats(ctx context.Context) int {
	if e.Manual() {
		return 0
	}
	contacts, err := e.Store.PausedRealContacts(ctx)
	if err != nil {
		e.Log.Printf("buscar chats en pausa: %v", err)
		return 0
	}
	n := 0
	for _, c := range contacts {
		if err := e.Store.SetAIPaused(ctx, c.Phone, false); err != nil {
			e.Log.Printf("devolver el chat a la IA: %v", err)
			continue
		}
		e.Store.Audit(ctx, c.Phone, "dueno", "ia_reanudada", "")
		e.Events.Publish(Event{Type: "contacto", Phone: c.Phone})
		n++
	}
	return n
}

// NotifyCustomer implements sales.Notifier: system messages (approval,
// tracking number, payment received) go into the chat and over WhatsApp.
func (e *Engine) NotifyCustomer(ctx context.Context, phone, text string) error {
	if e.Manual() {
		// Preserve an auditable notice rather than sending an unsolicited system message.
		_, _ = e.Store.AddAlert(ctx, store.Alert{Phone: phone, Kind: store.AlertInfo, Message: "Aviso pendiente de revisión manual: " + text})
		e.Events.Publish(Event{Type: "alerta", Phone: phone})
		return nil
	}
	c, err := e.Store.GetContact(ctx, phone)
	if err != nil {
		return err
	}
	return e.deliver(ctx, c, store.SenderSystem, text, 0)
}

// NotifyOwner implements sales.Notifier: alerts to the owner's own WhatsApp
// (if configured) and to the open panels.
func (e *Engine) NotifyOwner(ctx context.Context, text string) {
	e.Events.Publish(Event{Type: "alerta", Text: text})
	owner := strings.TrimSpace(e.neg().Notificar.WhatsAppDueno)
	if e.Manual() || owner == "" || !e.waReady() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := e.sendOwnerNotice(ctx, owner, text); err != nil {
			// Usually the owner has not written to the business number in the
			// last 24 h (WhatsApp only allows free text inside that window).
			e.Log.Printf("aviso al dueño: %v", err)
		}
	}()
}

func (e *Engine) TestOwnerNotice(ctx context.Context) (string, error) {
	owner := strings.TrimSpace(e.neg().Notificar.WhatsAppDueno)
	return e.sendOwnerNotice(ctx, owner, "Prueba de aviso de asistencia. Sofía usará este número para avisarte si necesita ayuda en un chat.")
}

func (e *Engine) sendOwnerNotice(ctx context.Context, owner, text string) (string, error) {
	if owner == "" {
		return "", errors.New("guarda primero tu número en Conexiones → Asistencia")
	}
	if !e.waReady() {
		return "", errors.New("el canal de WhatsApp está desconectado")
	}
	return e.WA.SendText(ctx, owner, "Dropshipper: "+text)
}

// Close stops pending timers and waits for running answers.
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	for _, t := range e.timers {
		t.timer.Stop()
	}
	e.mu.Unlock()
	e.wg.Wait()
}
