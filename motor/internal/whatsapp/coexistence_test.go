package whatsapp

import "testing"

func TestCoexistenceWebhookHistoryAndEchoes(t *testing.T) {
	body := []byte(`{"entry":[{"changes":[{"field":"smb_message_echoes","value":{"message_echoes":[{"from":"573000000000","to":"56911111111","id":"echo1","timestamp":"1761600100","type":"text","text":{"body":"Envío gratis"}}]}},{"field":"history","value":{"history":[{"threads":[{"id":"56911111111","messages":[{"from":"56911111111","id":"old1","timestamp":"1761600000","type":"text","text":{"body":"Estoy en Medellín"}},{"from":"573000000000","to":"56911111111","id":"old2","timestamp":"1761600030","type":"text","text":{"body":"¿En qué sector?"}}]}]}]}}]}]}`)
	msgs, _, err := ParseWebhook(body)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("mensajes: %+v; %v", msgs, err)
	}
	if !msgs[0].Outgoing || msgs[0].History || msgs[0].From != "56911111111" || msgs[0].Text != "Envío gratis" {
		t.Fatalf("eco: %+v", msgs[0])
	}
	if msgs[1].Outgoing || !msgs[1].History || msgs[1].Text != "Estoy en Medellín" {
		t.Fatalf("historial cliente: %+v", msgs[1])
	}
	if !msgs[2].Outgoing || !msgs[2].History || msgs[2].From != "56911111111" {
		t.Fatalf("historial tienda: %+v", msgs[2])
	}
}
