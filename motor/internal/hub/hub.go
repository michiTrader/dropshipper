// Package hub owns the live integrations (AI, WhatsApp, Wompi) and rebuilds
// them whenever the settings change, from the panel or from the terminal.
package hub

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/payments"
	"github.com/michiTrader/dropshipper/motor/internal/settings"
	"github.com/michiTrader/dropshipper/motor/internal/tunnel"
	"github.com/michiTrader/dropshipper/motor/internal/whatsapp"
	"github.com/michiTrader/dropshipper/motor/internal/whatsweb"
)

// TestTimeout bounds every "probar conexión" call.
const TestTimeout = 25 * time.Second

// Hub holds the integrations built from the current settings.
type Hub struct {
	AI *llm.Switch
	// Web is the WhatsApp Web session (nil in the command-line tool). The hub
	// switches it on or off according to the selected channel.
	Web *whatsweb.Manager
	// Tunnel is the ngrok public address for the webhooks (nil in the
	// command-line tool). The hub opens or closes it with the settings.
	Tunnel *tunnel.Manager
	// CloudOrigin is immutable after startup; the VPS has its own HTTPS address.
	CloudOrigin string
	// Manager lets the hub save a renewed Dropi session (nil = not saved).
	Manager *settings.Manager

	mu    sync.RWMutex
	cur   settings.Settings
	wa    *whatsapp.Client
	wompi *payments.Wompi
	dropi dropi.API
}

// New creates an empty hub.
func New() *Hub { return &Hub{AI: &llm.Switch{}} }

// Apply rebuilds the integrations from settings.
func (h *Hub) Apply(s settings.Settings) {
	h.mu.Lock()
	h.cur = s
	h.wa, h.wompi = nil, nil
	if s.WhatsApp.UsesCloud() {
		h.wa = whatsapp.New(s.WhatsApp.Token, s.WhatsApp.PhoneNumberID, s.WhatsApp.GraphVersion)
	}
	if s.Wompi.Enabled() {
		h.wompi = payments.NewWompi(s.Wompi.PrivateKey, s.Wompi.EventsSecret, s.Wompi.Sandbox)
	}
	h.applyDropiLocked(s.Dropi)
	h.mu.Unlock()
	h.Web.Configure(s.WhatsApp.UsesWeb(), nil)
	h.Tunnel.Configure(h.CloudOrigin == "" && s.Ngrok.Enabled, s.Ngrok.Token, s.Ngrok.Domain)

	if p, ok := s.Active(); ok && p.Ready() {
		c := llm.NewClient(p.BaseURL, p.APIKey)
		c.AllowNoKey = p.NoKey
		h.AI.Set(c, p.Model, p.Temperature)
	} else {
		h.AI.Set(nil, "", nil)
	}
}

// PublicBase is the address the outside world reaches the webhooks at: the live
// ngrok tunnel when it is up, otherwise the saved public address (may be "").
func (h *Hub) PublicBase() (base, source string) {
	if h.CloudOrigin != "" {
		return h.CloudOrigin, "nube"
	}
	if u := h.Tunnel.URL(); u != "" {
		return u, "tunel"
	}
	if u := h.Settings().General.PublicURL; u != "" {
		return u, "publica"
	}
	return "", "local"
}

// Settings returns the settings last applied.
func (h *Hub) Settings() settings.Settings {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cur
}

// TranscribeVoice can be enabled independently of the chat model.
func (h *Hub) TranscribeVoice(ctx context.Context, extension string, audio io.Reader) (string, error) {
	p, ok := h.Settings().IA.AudioProvider()
	if !ok {
		return "", nil
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return llm.Speech(ctx, client, p.AudioBackend(), p.APIKey, extension, audio)
}

// WhatsApp returns the live Cloud API client (nil when that channel is not the
// selected one or is not configured).
func (h *Hub) WhatsApp() *whatsapp.Client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.wa
}

func (h *Hub) SendProductMedia(ctx context.Context, to, mime string, data []byte) (string, error) {
	if h.Settings().WhatsApp.UsesWeb() {
		return h.Web.SendProductMedia(ctx, to, mime, data)
	}
	if client := h.WhatsApp(); client != nil {
		return client.SendProductMedia(ctx, to, mime, data)
	}
	return "", whatsapp.ErrNotConfigured
}

// Wompi returns the live Wompi client (nil when not configured).
func (h *Hub) Wompi() *payments.Wompi {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.wompi
}

// applyDropiLocked picks the Dropi client: the MCP login wins over the REST
// token. The same login keeps its live client (open session, tool cache).
func (h *Hub) applyDropiLocked(d config.DropiConfig) {
	switch {
	case d.UsesMCP():
		if cur, ok := h.dropi.(*dropi.MCPAPI); ok && cur.Identity() == d.MCPClientID+"|"+d.MCPTokenURL+"|"+dropi.MCPEndpoint {
			return
		}
		id := d.MCPClientID
		api := dropi.NewMCPAPI(dropi.MCPConfig{
			URL:      dropi.MCPEndpoint,
			ClientID: id,
			TokenURL: d.MCPTokenURL,
			Tokens:   dropi.Tokens{Access: d.MCPAccess, Refresh: d.MCPRefresh, Expires: d.MCPExpires},
			OnTokens: func(t dropi.Tokens) { h.saveMCP(id, t) },
			Logf:     log.Printf,
		})
		api.NeedLogin = func() { h.flagNeedLogin(id) }
		h.dropi = api
	case strings.TrimSpace(d.Token) != "":
		h.dropi = dropi.New(d.Token, d.Sandbox)
	default:
		h.dropi = nil
	}
}

// saveMCP stores a renewed Dropi session, unless the owner has logged in again
// (another client id) in the meantime.
func (h *Hub) saveMCP(clientID string, t dropi.Tokens) {
	if h.Manager == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = h.Manager.Update(ctx, func(st *settings.Settings) error {
		if st.Dropi.MCPClientID != clientID {
			return errors.New("sesión reemplazada")
		}
		st.Dropi.MCPAccess, st.Dropi.MCPRefresh, st.Dropi.MCPExpires = t.Access, t.Refresh, t.Expires
		st.Dropi.MCPStale = false
		return nil
	})
}

// flagNeedLogin records that Dropi no longer accepts the saved session, so the
// panel can ask the owner to connect again.
func (h *Hub) flagNeedLogin(clientID string) {
	if h.Manager == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = h.Manager.Update(ctx, func(st *settings.Settings) error {
		if st.Dropi.MCPClientID != clientID || st.Dropi.MCPStale {
			return errors.New("sin cambios")
		}
		st.Dropi.MCPStale = true
		return nil
	})
}

// Dropi returns the live Dropi client (nil when neither a login nor a token is set).
func (h *Hub) Dropi() dropi.API {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.dropi
}

// DropiProductWithDetails augments the MCP catalog entry with the integrations
// API detail when the configured Dropi login exposes only the product list.
func (h *Hub) DropiProductWithDetails(ctx context.Context, id string) (dropi.Product, error) {
	p, err, _ := h.dropiProductDetails(ctx, id)
	return p, err
}

// DropiProductDescription reports detail lookup failures even when the catalog
// lookup succeeded and is usable for stock or pricing.
func (h *Hub) DropiProductDescription(ctx context.Context, id string) (dropi.Product, error) {
	p, err, detailErr := h.dropiProductDetails(ctx, id)
	if detailErr != nil {
		return p, detailErr
	}
	return p, err
}

func (h *Hub) dropiProductDetails(ctx context.Context, id string) (dropi.Product, error, error) {
	client := h.Dropi()
	if client == nil {
		return dropi.Product{}, errors.New("Dropi no está conectado"), nil
	}
	p, err := client.Product(ctx, id)
	config := h.Settings().Dropi
	if _, mcp := client.(*dropi.MCPAPI); !mcp || p.Details != "" || strings.TrimSpace(config.Token) == "" {
		return p, err, nil
	}
	detail, detailErr := dropi.New(config.Token, config.Sandbox).Product(ctx, id)
	if detailErr != nil {
		return p, err, detailErr
	}
	if err != nil {
		return detail, nil, nil
	}
	p.Details = detail.Details
	return p, nil, nil
}

// Channel is the selected WhatsApp channel ("cloud" or "web").
func (h *Hub) Channel() string { return h.Settings().WhatsApp.Channel() }

// Available reports whether WhatsApp sending works right now through the
// selected channel. It lets the conversation engine decide at call time.
func (h *Hub) Available() bool {
	if h.Channel() == config.ChannelWeb {
		return h.Web.Available()
	}
	return h.WhatsApp() != nil
}

// SendText sends through the selected channel.
func (h *Hub) SendText(ctx context.Context, to, text string) (string, error) {
	if h.Channel() == config.ChannelWeb {
		return h.Web.SendText(ctx, to, text)
	}
	c := h.WhatsApp()
	if c == nil {
		return "", whatsapp.ErrNotConfigured
	}
	return c.SendText(ctx, to, text)
}

// MarkRead marks a customer message as read (and shows "escribiendo...").
func (h *Hub) MarkRead(ctx context.Context, waID string, typing bool) error {
	if h.Channel() == config.ChannelWeb {
		return h.Web.MarkRead(ctx, waID, typing)
	}
	c := h.WhatsApp()
	if c == nil {
		return whatsapp.ErrNotConfigured
	}
	return c.MarkRead(ctx, waID, typing)
}

// LinksAvailable reports whether automatic payment links can be created.
func (h *Hub) LinksAvailable() bool { return h.Wompi() != nil }

// CreateLink creates a Wompi payment link with the current client.
func (h *Hub) CreateLink(ctx context.Context, reference, description string, amount int64) (string, string, error) {
	w := h.Wompi()
	if w == nil {
		return "", "", errors.New("Wompi no está configurado")
	}
	return w.CreateLink(ctx, reference, description, amount)
}
