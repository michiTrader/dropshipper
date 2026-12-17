package saascloud

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const demoWebhook = `{
 "object":"whatsapp_business_account",
 "entry":[
  {"id":"91","changes":[
    {"field":"messages","value":{
      "messaging_product":"whatsapp",
      "metadata":{"display_phone_number":"+57 300 000 0000","phone_number_id":"10001"},
      "contacts":[{"wa_id":"573000000001","profile":{"name":"Not retained"}}],
      "messages":[
        {"from":"573000000001","id":"wamid.demo1","timestamp":"1700000000","type":"text","text":{"body":"Hola 👋\n¿Tienen catálogo?"}},
        {"from":"573000000001","id":"wamid.demo2","timestamp":"1700000001","type":"image","image":{"id":"private-media-id","caption":"private-caption"}}
      ],
      "statuses":[{"id":"status-message","status":"read"}]
    }},
    {"field":"smb_message_echoes","value":{"messages":[{"id":"echo","type":"text"}]}}
  ]},
  {"id":"92","changes":[{"field":"messages","value":{
    "messaging_product":"whatsapp","metadata":{"phone_number_id":"20002"},
    "messages":[{"from":"+573000000002","id":"wamid.demo3","timestamp":"1700000002","type":"text","text":{"body":"Segundo negocio"}}]
  }}]}
 ]}`

func signedWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyChallenge(t *testing.T) {
	const expected = "SYNTHETIC-verify-secret"
	got, err := VerifyChallenge(expected, "subscribe", expected, "123456789")
	if err != nil || got != "123456789" {
		t.Fatalf("challenge not returned: %q %v", got, err)
	}
	for _, test := range []struct {
		mode, token, challenge string
		want                   error
	}{
		{"unsubscribe", expected, "123", ErrWebhookUnauthorized},
		{"subscribe", "bad", "123", ErrWebhookUnauthorized},
		{"subscribe", "", "123", ErrWebhookUnauthorized},
		{"subscribe", expected, "", ErrWebhookInvalid},
		{"subscribe", expected, "a\nb", ErrWebhookInvalid},
		{"subscribe", expected, strings.Repeat("a", 513), ErrWebhookInvalid},
	} {
		if got, err := VerifyChallenge(expected, test.mode, test.token, test.challenge); got != "" || !errors.Is(err, test.want) {
			t.Errorf("invalid challenge passed: got %q %v", got, err)
		}
	}
	if got, err := VerifyChallenge("", "subscribe", "", "123"); got != "" || !errors.Is(err, ErrWebhookUnauthorized) {
		t.Fatal("unconfigured verifier accepted request")
	}
}

func TestVerifyWebhookSignature(t *testing.T) {
	const secret = "SYNTHETIC-app-secret"
	body := []byte(demoWebhook)
	sig := signedWebhook(secret, body)
	if err := VerifyWebhookSignature(secret, body, sig); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		secret string
		body   []byte
		sig    string
		want   error
	}{
		{secret, append(append([]byte{}, body...), '\n'), sig, ErrWebhookUnauthorized},
		{"wrong", body, sig, ErrWebhookUnauthorized},
		{"", body, signedWebhook("", body), ErrWebhookUnauthorized},
		{secret, body, "", ErrWebhookUnauthorized},
		{secret, body, "sha1=" + strings.Repeat("a", 40), ErrWebhookUnauthorized},
		{secret, body, "sha256=" + strings.Repeat("x", 64), ErrWebhookUnauthorized},
		{secret, body, sig + "," + sig, ErrWebhookUnauthorized},
		{secret, make([]byte, MaxWebhookBodyBytes+1), sig, ErrWebhookTooLarge},
	} {
		if err := VerifyWebhookSignature(test.secret, test.body, test.sig); !errors.Is(err, test.want) {
			t.Errorf("verification got %v want %v", err, test.want)
		}
	}
}

func TestParseWebhookRoutingAndDataMinimization(t *testing.T) {
	got, err := ParseWebhook([]byte(demoWebhook))
	want := []InboundEvent{
		{PhoneNumberID: "10001", MessageID: "wamid.demo1", Sender: "+573000000001", Kind: "text", Text: "Hola 👋\n¿Tienen catálogo?", Timestamp: 1700000000},
		{PhoneNumberID: "10001", MessageID: "wamid.demo2", Sender: "+573000000001", Kind: "unsupported", Timestamp: 1700000001},
		{PhoneNumberID: "20002", MessageID: "wamid.demo3", Sender: "+573000000002", Kind: "text", Text: "Segundo negocio", Timestamp: 1700000002},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected events %#v %v", got, err)
	}
	encoded, _ := json.Marshal(got)
	for _, private := range []string{"Not retained", "private-media-id", "private-caption", "status-message", "echo", "display_phone_number"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("unexpected retained field: %q", private)
		}
	}
}

func TestParseWebhookIgnoresStatusAndUnknownChanges(t *testing.T) {
	status := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"statuses":[{"id":"wamid.x","status":"read"}]}},{"field":"history","value":{"messages":[{"id":"must-not-ingest"}]}}]}]}`
	got, err := ParseWebhook([]byte(status))
	if len(got) != 0 || err != nil {
		t.Fatalf("non-inbound data yielded events: %#v %v", got, err)
	}
}

func TestParseWebhookRejectsMalformedBatch(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"wrong object", strings.Replace(demoWebhook, "whatsapp_business_account", "page", 1)},
		{"missing entry", `{"object":"whatsapp_business_account"}`},
		{"invalid phone ID", strings.Replace(demoWebhook, `"10001"`, `"../10001"`, 1)},
		{"wrong messaging product", strings.Replace(demoWebhook, `"messaging_product":"whatsapp"`, `"messaging_product":"wrong"`, 1)},
		{"invalid sender", strings.Replace(demoWebhook, `"from":"573000000001"`, `"from":"+012345678"`, 1)},
		{"missing sender", strings.Replace(demoWebhook, `"from":"573000000001",`, "", 1)},
		{"blank id", strings.Replace(demoWebhook, `"id":"wamid.demo1"`, `"id":" "`, 1)},
		{"overlong ID", strings.Replace(demoWebhook, "wamid.demo1", strings.Repeat("a", 513), 1)},
		{"invalid timestamp", strings.Replace(demoWebhook, "1700000000", "-1", 1)},
		{"noncanonical timestamp", strings.Replace(demoWebhook, "1700000000", "+1700000000", 1)},
		{"invalid timestamp high", strings.Replace(demoWebhook, "1700000000", "253402300800", 1)},
		{"late batch invalid", strings.Replace(demoWebhook, `"id":"wamid.demo3"`, `"id":""`, 1)},
		{"no text body", strings.Replace(demoWebhook, `"body":"Hola 👋\n¿Tienen catálogo?"`, `"no_body":"x"`, 1)},
		{"control in text", strings.Replace(demoWebhook, "Hola", `H\u0000ola`, 1)},
		{"too many runes", strings.Replace(demoWebhook, "Hola", strings.Repeat("a", 4097), 1)},
		{"bad value", strings.Replace(demoWebhook, `"field":"messages","value":{`, `"field":"messages","value":null,"skip":{`, 1)},
		{"duplicate keys", strings.Replace(demoWebhook, `"phone_number_id":"10001"`, `"phone_number_id":"10001","phone_number_id":"20002"`, 1)},
		{"case-alias keys", strings.Replace(demoWebhook, `"phone_number_id":"10001"`, `"phone_number_id":"10001","PHONE_NUMBER_ID":"20002"`, 1)},
		{"trailing value", demoWebhook + " {}"},
		{"invalid UTF-8", strings.Replace(demoWebhook, "Hola", string([]byte{0xff}), 1)},
		{"too deeply nested", `{"object":"whatsapp_business_account","entry":[],"extra":` + strings.Repeat("[", 70) + "0" + strings.Repeat("]", 70) + "}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseWebhook([]byte(test.body))
			if !errors.Is(err, ErrWebhookInvalid) || got != nil {
				t.Fatalf("invalid batch returned %d events, err %v", len(got), err)
			}
		})
	}
	if got, err := ParseWebhook(make([]byte, MaxWebhookBodyBytes+1)); got != nil || !errors.Is(err, ErrWebhookTooLarge) {
		t.Fatal("oversized batch not rejected")
	}
}
