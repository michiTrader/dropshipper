package convo

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/agent"
	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

func TestAmbiguousPriceAndDimensionsAskForProductInTextAndVoice(t *testing.T) {
	const question = "Buenos días, sí señora, ¿qué precio tiene eso? ¿En qué medida son? Muchas gracias."
	for _, kind := range []string{"text", "audio"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t, manualNegocio())
			r.eng.Debounce = time.Hour
			ctx := t.Context()
			if _, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: "PIZARRA", Name: "Pizarra LED", Active: true, Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}}); err != nil {
				t.Fatal(err)
			}
			in := Inbound{Phone: "sim-ambiguous", Kind: kind, Text: question, Simulated: true}
			if kind == "audio" {
				seller := r.eng.Agent.(*agent.Seller)
				seller.MediaDir = t.TempDir()
				in.Text, in.MediaPath = "", "sample.ogg"
				if err := os.WriteFile(filepath.Join(seller.MediaDir, in.MediaPath), []byte("sample"), 0o600); err != nil {
					t.Fatal(err)
				}
				seller.Voice = func(context.Context, string, io.Reader) (string, error) { return question, nil }
			}
			if err := r.eng.HandleInbound(ctx, in); err != nil {
				t.Fatal(err)
			}
			r.eng.Reply(ctx, in.Phone)
			out := lastOut(t, r.st, in.Phone)
			if len(out) != 1 || !strings.Contains(out[0].Body, "¿Qué producto estás buscando?") || len(r.llm.seen) != 0 {
				t.Fatalf("respuesta: %+v, llamadas al modelo: %d", out, len(r.llm.seen))
			}
		})
	}
}

func TestVoiceNoteGetsOneReplyWithoutRepeatingPresentation(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	seller := r.eng.Agent.(*agent.Seller)
	seller.MediaDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(seller.MediaDir, "sample.ogg"), []byte("sample"), 0o600); err != nil {
		t.Fatal(err)
	}
	seller.Voice = func(_ context.Context, ext string, audio io.Reader) (string, error) {
		raw, err := io.ReadAll(audio)
		if err != nil || ext != ".ogg" || string(raw) != "sample" {
			t.Fatalf("la nota no llegó completa: %q, %q, %v", ext, raw, err)
		}
		return "¿Cuánto valen dos tableros?", nil
	}
	settings := r.eng.Negocio.Get()
	settings.NombreTienda, settings.Persona.Nombre = "Vantora Store", "Sofía"
	r.eng.Negocio.Set(settings)
	r.eng.Debounce = time.Hour
	phone := "sim-voice"
	for _, in := range []Inbound{
		{Phone: phone, Text: "Hola", Simulated: true},
		{Phone: phone, Kind: "audio", MediaPath: "sample.ogg", Simulated: true},
	} {
		if in.Kind == "audio" {
			r.llm.push(
				text("Dos tableros cuestan $179.800."),
				call("quote", "cotizar_volumen", map[string]any{"producto_sku": r.sv.Catalog.Default().SKU, "cantidad": 2}),
				text("¡Hola! Soy Sofía del equipo de Aventura Store. 😊\n\nDos tableros salen en $149.900.\n\nEl envío es gratis."),
			)
		}
		if err := r.eng.HandleInbound(ctx, in); err != nil {
			t.Fatal(err)
		}
		r.eng.Reply(ctx, phone)
	}
	if requests := r.llm.seen; len(requests) != 3 || !strings.Contains(requests[0].Messages[len(requests[0].Messages)-1].Content, "¿Cuánto valen dos tableros?") || !strings.Contains(requests[2].Messages[len(requests[2].Messages)-1].Content, `"total_productos_cop":149900`) {
		t.Fatal("la IA no recibió la pregunta de la nota de voz")
	}
	turns, err := r.st.Messages(ctx, phone, 0, 0)
	if err != nil || len(turns) < 4 || turns[2].Transcript != "¿Cuánto valen dos tableros?" {
		t.Fatalf("la transcripción y su respuesta debían guardarse: %v, %v", turns, err)
	}
	var bubbles []string
	for _, turn := range turns[3:] {
		if turn.Direction != "out" || turn.ReplyToID != turns[2].ID {
			t.Fatalf("respuesta inesperada: %+v", turn)
		}
		bubbles = append(bubbles, turn.Body)
	}
	body := strings.Join(bubbles, " ")
	if strings.Contains(body, "Sofía") || strings.Contains(body, "Hola") || !strings.Contains(body, "$149.900") || strings.Count(body, "envío es gratis") != 1 {
		t.Fatalf("respuesta con saludo repetido o incompleta: %q", body)
	}
}

func TestVoiceUnavailableGetsOneClearResponse(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	r.eng.Debounce = time.Hour
	phone := "sim-voice-unreadable"
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Kind: "audio", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	r.eng.Reply(ctx, phone)
	turns, err := r.st.Messages(ctx, phone, 0, 0)
	if err != nil || len(turns) != 2 || !strings.Contains(turns[1].Body, "¿Me escribes") || len(r.llm.seen) > 0 {
		t.Fatalf("la nota quedó sin respuesta o recibió mensajes de más: %v, %v", turns, err)
	}
}
