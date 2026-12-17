package saascloud

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxWebhookBodyBytes bounds both the HTTP read (by the caller) and decoding.
const MaxWebhookBodyBytes = 1 << 20

const (
	maxWebhookSecretBytes    = 4096
	maxWebhookChallengeBytes = 512
	maxWebhookMessages       = 1000
	maxWebhookMessageIDBytes = 512
	maxWebhookTextBytes      = 16384
	maxWebhookTextRunes      = 4096
)

var (
	// Static errors intentionally contain no provider data or credentials.
	ErrWebhookUnauthorized = errors.New("webhook no autorizado")
	ErrWebhookInvalid      = errors.New("webhook inválido")
	ErrWebhookTooLarge     = errors.New("webhook demasiado grande")
)

// InboundEvent is the deliberately minimal set of data required to route a
// message to a verified number. Sender is canonical E.164; Timestamp is Unix
// seconds. Kind is either text or unsupported. No media URL/ID, contacts,
// status updates, message echoes, history imports, or other raw fields survive
// parsing. This type contains customer data; do not write it to application logs.
type InboundEvent struct {
	PhoneNumberID string
	MessageID     string
	Sender        string
	Kind          string
	Text          string
	Timestamp     int64
}

// VerifyChallenge verifies Meta's subscription request. Return the original
// challenge for the HTTP caller to serve as plain text, never the verify token.
func VerifyChallenge(expectedToken, mode, suppliedToken, challenge string) (string, error) {
	if len(expectedToken) == 0 || len(expectedToken) > maxWebhookSecretBytes ||
		len(suppliedToken) == 0 || len(suppliedToken) > maxWebhookSecretBytes {
		return "", ErrWebhookUnauthorized
	}
	// Compare fixed-length digests so that the comparison does not reveal
	// the expected token's length through subtle.ConstantTimeCompare.
	expected := sha256.Sum256([]byte(expectedToken))
	supplied := sha256.Sum256([]byte(suppliedToken))
	if subtle.ConstantTimeCompare(expected[:], supplied[:]) != 1 || mode != "subscribe" {
		return "", ErrWebhookUnauthorized
	}
	if !visibleASCII(challenge, maxWebhookChallengeBytes) {
		return "", ErrWebhookInvalid
	}
	return challenge, nil
}

// VerifyWebhookSignature checks the exact request bytes before the caller
// parses them. The caller must reject duplicate signature header values and
// cap the HTTP body read; this function does not perform any network I/O.
func VerifyWebhookSignature(appSecret string, body []byte, signature string) error {
	if len(body) > MaxWebhookBodyBytes {
		return ErrWebhookTooLarge
	}
	const prefix = "sha256="
	if len(appSecret) == 0 || len(appSecret) > maxWebhookSecretBytes ||
		len(signature) != len(prefix)+2*sha256.Size || !strings.HasPrefix(signature, prefix) {
		return ErrWebhookUnauthorized
	}
	digest, err := hex.DecodeString(signature[len(prefix):])
	if err != nil {
		return ErrWebhookUnauthorized
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write(body)
	if !hmac.Equal(digest, mac.Sum(nil)) {
		return ErrWebhookUnauthorized
	}
	return nil
}

// ParseWebhook extracts only inbound WhatsApp messages. It is not an
// authentication function: callers must verify the raw body signature first.
// Reject malformed/ambiguous batches before returning any events so callers
// can persist or retry them consistently. Unrelated change fields and status
// notifications are ignored without exposing provider data.
func ParseWebhook(body []byte) ([]InboundEvent, error) {
	if len(body) > MaxWebhookBodyBytes {
		return nil, ErrWebhookTooLarge
	}
	if len(body) == 0 || !utf8.Valid(body) || !unambiguousJSON(body) {
		return nil, ErrWebhookInvalid
	}
	var envelope struct {
		Object string `json:"object"`
		Entry  []struct {
			Changes []struct {
				Field string          `json:"field"`
				Value json.RawMessage `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Object != "whatsapp_business_account" || envelope.Entry == nil {
		return nil, ErrWebhookInvalid
	}
	events := make([]InboundEvent, 0)
	for _, entry := range envelope.Entry {
		for _, change := range entry.Changes {
			if change.Field != "messages" {
				continue
			}
			var value struct {
				Product  string `json:"messaging_product"`
				Metadata struct {
					PhoneID string `json:"phone_number_id"`
				} `json:"metadata"`
				Messages []struct {
					From      string `json:"from"`
					ID        string `json:"id"`
					Timestamp string `json:"timestamp"`
					Type      string `json:"type"`
					Text      struct {
						Body string `json:"body"`
					} `json:"text"`
				} `json:"messages"`
			}
			// Require an object value even for status-only notifications.
			trimmed := bytes.TrimSpace(change.Value)
			if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &value) != nil {
				return nil, ErrWebhookInvalid
			}
			if len(value.Messages) == 0 {
				continue
			}
			if value.Product != "whatsapp" || !idPattern.MatchString(value.Metadata.PhoneID) ||
				len(events)+len(value.Messages) > maxWebhookMessages {
				return nil, ErrWebhookInvalid
			}
			for _, msg := range value.Messages {
				sender := msg.From
				if !strings.HasPrefix(sender, "+") {
					sender = "+" + sender
				}
				timestamp, err := strconv.ParseInt(msg.Timestamp, 10, 64)
				if err != nil || timestamp <= 0 || timestamp > 253402300799 ||
					strconv.FormatInt(timestamp, 10) != msg.Timestamp || !phonePattern.MatchString(sender) ||
					!visibleASCII(msg.ID, maxWebhookMessageIDBytes) || !visibleASCII(msg.Type, 64) {
					return nil, ErrWebhookInvalid
				}
				event := InboundEvent{PhoneNumberID: value.Metadata.PhoneID, MessageID: msg.ID, Sender: sender,
					Kind: "unsupported", Timestamp: timestamp}
				if msg.Type == "text" {
					if !validWebhookText(msg.Text.Body) {
						return nil, ErrWebhookInvalid
					}
					event.Kind = "text"
					event.Text = msg.Text.Body
				}
				events = append(events, event)
			}
		}
	}
	return events, nil
}

func visibleASCII(value string, limit int) bool {
	if len(value) == 0 || len(value) > limit {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '!' || value[i] > '~' {
			return false
		}
	}
	return true
}

func validWebhookText(value string) bool {
	if len(value) == 0 || len(value) > maxWebhookTextBytes || utf8.RuneCountInString(value) > maxWebhookTextRunes {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// unambiguousJSON detects duplicate keys, including case aliases that the
// encoding/json struct decoder would otherwise treat as the same field. A
// bounded recursive descent also rejects abnormally deep untrusted structures
// before the regular decoder traverses them.
func unambiguousJSON(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if !walkJSON(dec, 0) {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

func walkJSON(dec *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			s, ok := key.(string)
			if err != nil || !ok {
				return false
			}
			// Unicode simple fold matches case-insensitive struct field names;
			// lower-casing plus uppercase includes special folded aliases.
			s = strings.Map(func(r rune) rune {
				lowest := r
				for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
					if next < lowest {
						lowest = next
					}
				}
				return lowest
			}, s)
			if seen[s] {
				return false
			}
			seen[s] = true
			if !walkJSON(dec, depth+1) {
				return false
			}
		}
		close, err := dec.Token()
		return err == nil && close == json.Delim('}')
	case json.Delim('['):
		for dec.More() {
			if !walkJSON(dec, depth+1) {
				return false
			}
		}
		close, err := dec.Token()
		return err == nil && close == json.Delim(']')
	case json.Delim('}'), json.Delim(']'):
		return false
	default:
		return true
	}
}
