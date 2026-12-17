package saasauth

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/saascloud"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// ConfigureWebhook enables the authenticated receive-only endpoint before serving.
// Its app secret is separate from individual business credentials.
func (s *Server) ConfigureWebhook(appSecret, verifyToken string) error {
	if s.cloudVerifier == nil || s.webhookSecret != "" || len(appSecret) < 16 || len(appSecret) > 256 || len(verifyToken) < 32 || len(verifyToken) > 256 || strings.TrimSpace(appSecret) != appSecret || strings.TrimSpace(verifyToken) != verifyToken || appSecret == verifyToken {
		return errors.New("configuración webhook inválida")
	}
	s.webhookSecret, s.webhookToken = appSecret, verifyToken
	return nil
}
func (s *Server) webhookChallenge(w http.ResponseWriter, r *http.Request) {
	if s.webhookSecret == "" {
		fail(w, 503, "recepción no habilitada")
		return
	}
	q := r.URL.Query()
	for _, k := range []string{"hub.mode", "hub.verify_token", "hub.challenge"} {
		if len(q[k]) != 1 {
			fail(w, 403, "verificación inválida")
			return
		}
	}
	challenge, err := saascloud.VerifyChallenge(s.webhookToken, q.Get("hub.mode"), q.Get("hub.verify_token"), q.Get("hub.challenge"))
	if err != nil {
		fail(w, 403, "verificación inválida")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(200)
	_, _ = io.WriteString(w, challenge)
}
func (s *Server) webhookReceive(w http.ResponseWriter, r *http.Request) {
	if s.webhookSecret == "" {
		fail(w, 503, "recepción no habilitada")
		return
	}
	if len(r.Header.Values("X-Hub-Signature-256")) != 1 {
		fail(w, 403, "firma inválida")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, saascloud.MaxWebhookBodyBytes))
	if err != nil {
		fail(w, 413, "solicitud demasiado grande o incompleta")
		return
	}
	if saascloud.VerifyWebhookSignature(s.webhookSecret, body, r.Header.Get("X-Hub-Signature-256")) != nil {
		fail(w, 403, "firma inválida")
		return
	}
	events, err := saascloud.ParseWebhook(body)
	if err != nil {
		fail(w, 400, "evento inválido")
		return
	}
	for _, event := range events {
		_, err = s.registry.StoreInboundMessage(r.Context(), tenancy.InboundMessage{ProviderPhoneID: event.PhoneNumberID, ProviderMessageID: event.MessageID, Sender: event.Sender, Kind: event.Kind, Text: event.Text, Timestamp: event.Timestamp})
		// Unknown/disabled identities are deliberately never routed. Acknowledge
		// signed events for other numbers without exposing their registration.
		if errors.Is(err, tenancy.ErrNotFound) {
			continue
		}
		if err != nil {
			fail(w, 503, "no se pudo registrar evento")
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}
func (s *Server) listConversations(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset, ok := operationPage(w, r)
	if !ok {
		return
	}
	rows, err := s.registry.ListConversations(r.Context(), u.ID, r.PathValue("id"), limit, offset)
	if err != nil {
		operationError(w, err)
		return
	}
	if rows == nil {
		rows = []tenancy.Conversation{}
	}
	sendJSON(w, 200, rows)
}
func (s *Server) listConversationMessages(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset, ok := operationPage(w, r)
	if !ok {
		return
	}
	rows, err := s.registry.ListConversationMessages(r.Context(), u.ID, r.PathValue("id"), r.PathValue("conversation"), limit, offset)
	if err != nil {
		operationError(w, err)
		return
	}
	if rows == nil {
		rows = []tenancy.ConversationMessage{}
	}
	sendJSON(w, 200, rows)
}
