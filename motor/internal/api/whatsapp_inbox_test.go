package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/settings"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestWhatsAppWebhookSavesBeforeAckAndCanBeReplayed(t *testing.T) {
	e := newEnv(t, "")
	ctx := context.Background()
	secret := "test-secret"
	if err := e.set.Update(ctx, func(s *settings.Settings) error {
		s.WhatsApp.AppSecret = secret
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	phone := "573001112233"
	product := e.srv.Catalog.Active()[0]
	product.MetaAdIDs = []string{"12012345"}
	if _, err := e.srv.Catalog.Save(ctx, product); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"entry":[{"changes":[{"value":{"messages":[{"from":%q,"id":"incoming-1","timestamp":%q,"type":"text","text":{"body":"precio?"},"referral":{"source_type":"ad","source_id":"12012345"}}]}}]}]}`, phone, fmt.Sprint(time.Now().Unix()))
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	post := func() int {
		req := httptest.NewRequest(http.MethodPost, "/webhook/whatsapp", strings.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
		resp := httptest.NewRecorder()
		e.h.ServeHTTP(resp, req)
		return resp.Code
	}
	e.srv.Engine.Debounce = time.Hour
	if code := post(); code != http.StatusOK {
		t.Fatalf("webhook status %d", code)
	}
	queuedID, _, err := e.srv.Store.NextWhatsAppWebhook(ctx)
	if err != nil || queuedID == 0 {
		t.Fatalf("evento no guardado al confirmar: %d, %v", queuedID, err)
	}
	if err := e.srv.drainWhatsAppInbox(ctx); err != nil {
		t.Fatal(err)
	}
	if code := post(); code != http.StatusOK {
		t.Fatalf("reintento status %d", code)
	}
	if err := e.srv.drainWhatsAppInbox(ctx); err != nil {
		t.Fatal(err)
	}
	messages, err := e.srv.Store.Messages(ctx, phone, 0, 0)
	if err != nil || len(messages) != 1 || messages[0].WAID != "incoming-1" || messages[0].AdSKU != product.SKU {
		t.Fatalf("mensajes tras el reintento: %v, %v", messages, err)
	}
	if _, _, err := e.srv.Store.NextWhatsAppWebhook(ctx); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("la bandeja no quedó vacía: %v", err)
	}
	if err := e.srv.Store.Close(); err != nil {
		t.Fatal(err)
	}
	if code := post(); code != http.StatusServiceUnavailable {
		t.Fatalf("se confirmó un mensaje que no se pudo guardar, status %d", code)
	}
}

func TestWhatsAppSyncPersistsEveryFragmentAndOwnerReply(t *testing.T) {
	e := newEnv(t, "")
	e.srv.Engine.Debounce = time.Hour
	ctx := t.Context()
	const phone = "56911111111"
	stamp := time.Now().Unix() - 120
	body := fmt.Sprintf(`{"entry":[{"changes":[{"value":{"messages":[{"from":%q,"id":"in-3","timestamp":%q,"type":"text","text":{"body":"Cuanto bale"}},{"from":%q,"id":"in-1","timestamp":%q,"type":"text","text":{"body":"Me interesa el helicóptero"}},{"from":%q,"id":"in-2","timestamp":%q,"type":"text","text":{"body":"Estoy en Medellín"}},{"from":%q,"id":"in-4","timestamp":%q,"type":"text","text":{"body":"Con envio"}}]}},{"field":"smb_message_echoes","value":{"message_echoes":[{"from":"573000000000","to":%q,"id":"out-1","timestamp":%q,"type":"text","text":{"body":"Envío gratis"}}]}}]}]}`, phone, fmt.Sprint(stamp+2), phone, fmt.Sprint(stamp), phone, fmt.Sprint(stamp+1), phone, fmt.Sprint(stamp+3), phone, fmt.Sprint(stamp+30))
	for i := 0; i < 2; i++ {
		if err := e.srv.Store.SaveWhatsAppWebhook(ctx, []byte(body)); err != nil {
			t.Fatal(err)
		}
		if err := e.srv.drainWhatsAppInbox(ctx); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := e.srv.Store.Messages(ctx, phone, 0, 0)
	if err != nil || len(ms) != 5 {
		t.Fatalf("mensajes: %+v; %v", ms, err)
	}
	for i, id := range []string{"in-1", "in-2", "in-3", "in-4", "out-1"} {
		if ms[i].WAID != id {
			t.Fatalf("orden: %+v", ms)
		}
	}
	if ms[4].Sender != store.SenderOwner || ms[4].Direction != store.DirOut {
		t.Fatalf("eco: %+v", ms[4])
	}
	if _, err := e.srv.Store.PendingReply(ctx, phone); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("la respuesta del dueño dejó un turno pendiente: %v", err)
	}
}

func TestCloudWebhookRejectsMissingSecretAndUnsignedEvents(t *testing.T) {
	e := newEnv(t, "")
	e.srv.CloudPanelOrigin = "https://example.test"
	post := func() int {
		req := httptest.NewRequest(http.MethodPost, "/webhook/whatsapp", strings.NewReader("{}"))
		resp := httptest.NewRecorder()
		e.h.ServeHTTP(resp, req)
		return resp.Code
	}
	if code := post(); code != http.StatusUnauthorized {
		t.Fatalf("missing secret accepted: %d", code)
	}
	if err := e.set.Update(t.Context(), func(s *settings.Settings) error {
		s.WhatsApp.AppSecret = "test-secret"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if code := post(); code != http.StatusUnauthorized {
		t.Fatalf("unsigned event accepted: %d", code)
	}
}
