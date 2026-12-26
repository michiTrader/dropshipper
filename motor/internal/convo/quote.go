package convo

import (
	"context"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// maxQuotedChars bounds the quoted text kept in a message and sent to the AI.
const maxQuotedChars = 600

// resolveQuote finds the message a WhatsApp reply points to. The stored copy
// wins (our own messages keep the exact text sent); the preview WhatsApp Web
// includes in the reply is the fallback for messages we do not have.
func (e *Engine) resolveQuote(ctx context.Context, quotedWAID, channelText string) (id, text, from string) {
	id = strings.TrimSpace(quotedWAID)
	text = strings.TrimSpace(channelText)
	if id == "" && text == "" {
		return "", "", ""
	}
	if id != "" {
		if original, err := e.Store.MessageByWAID(ctx, id); err == nil {
			if body := quotedBody(original); body != "" {
				text = body
			}
			switch original.Direction {
			case store.DirOut:
				from = store.QuoteFromBusiness
			case store.DirIn:
				from = store.QuoteFromCustomer
			}
		}
	}
	return id, truncateQuote(text), from
}

func quotedBody(m store.Message) string {
	if body := strings.TrimSpace(m.Body); body != "" {
		return body
	}
	if t := strings.TrimSpace(m.Transcript); t != "" {
		return t
	}
	switch m.Kind {
	case "image":
		return "[imagen]"
	case "video":
		return "[video]"
	case "audio":
		return "[nota de voz]"
	case "document":
		return "[documento]"
	case "sticker":
		return "[sticker]"
	case "location":
		return "[ubicación]"
	}
	return ""
}

func truncateQuote(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxQuotedChars {
		return s
	}
	return strings.TrimSpace(string(r[:maxQuotedChars-1])) + "…"
}
