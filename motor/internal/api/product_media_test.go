package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var sampleMP4 = []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")

func TestVideoUploadWithoutDescriptionIsAvailable(t *testing.T) {
	e := newEnv(t, "")
	p := e.srv.Catalog.Active()[0]
	path := "/api/materiales-producto/" + p.SKU
	if res := e.do("POST", path, map[string]any{"nombre": "demo.mp4", "data": base64.StdEncoding.EncodeToString(sampleMP4)}); res.Code != http.StatusCreated {
		t.Fatalf("subida de video: %s", res.Body)
	}
	items, err := e.srv.Store.ProductMediaList(t.Context(), p.SKU)
	if err != nil || len(items) != 1 || !items[0].Active || items[0].Description != "" {
		t.Fatalf("video sin descripción: %+v, %v", items, err)
	}
}

func TestManualChatAttachmentStoresVideoAndPausesAI(t *testing.T) {
	e := newEnv(t, "")
	const phone = "sim-adjunto"
	ctx := t.Context()
	if _, err := e.srv.Store.EnsureContact(ctx, phone, "Cliente de prueba", true); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("archivo", "prueba.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(sampleMP4); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/contactos/"+phone+"/adjuntos", &body)
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("envío: %d %s", rec.Code, rec.Body)
	}
	c, err := e.srv.Store.GetContact(ctx, phone)
	if err != nil || !c.AIPaused {
		t.Fatalf("chat: %+v %v", c, err)
	}
	ms, err := e.srv.Store.Messages(ctx, phone, 0, 10)
	if err != nil || len(ms) != 1 || ms[0].Sender != store.SenderOwner || ms[0].Kind != "video" || ms[0].Status != "simulado" {
		t.Fatalf("mensajes: %+v %v", ms, err)
	}
	if res := e.do("GET", "/media/"+ms[0].MediaPath, nil); res.Code != http.StatusOK || !bytes.Equal([]byte(res.Body), sampleMP4) {
		t.Fatalf("reproducción del archivo: HTTP %d", res.Code)
	}
}

func TestProductMediaAndChatBank(t *testing.T) {
	e := newEnv(t, "")
	product := e.srv.Catalog.Active()[0]
	path := "/api/materiales-producto/" + product.SKU
	data := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0}
	if r := e.do("POST", path, map[string]any{"nombre": "foto.jpg", "data": base64.StdEncoding.EncodeToString(data)}); r.Code != http.StatusCreated {
		t.Fatalf("subida: %v", r)
	}
	var items []store.ProductMedia
	r := e.do("GET", path, nil)
	if err := json.Unmarshal([]byte(r.Body), &items); err != nil || len(items) != 1 || !items[0].Active {
		t.Fatalf("materiales: %s (%v)", r.Body, err)
	}
	ctx := t.Context()
	if _, err := e.srv.Store.EnsureContact(ctx, "573001234567", "Cliente", false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.Store.AddMessage(ctx, store.Message{Phone: "573001234567", Direction: store.DirIn, Sender: store.SenderCustomer, Body: "regalo para navidad"}); err != nil {
		t.Fatal(err)
	}
	var contacts []store.Contact
	r = e.do("GET", "/api/contactos?q=navidad&limite=50", nil)
	if err := json.Unmarshal([]byte(r.Body), &contacts); err != nil || len(contacts) != 1 {
		t.Fatalf("búsqueda: %s (%v)", r.Body, err)
	}
}
