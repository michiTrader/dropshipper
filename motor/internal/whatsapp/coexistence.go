package whatsapp

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type syncedMessage struct {
	From, To, ID, Timestamp, Type string
	Text                          struct {
		Body string `json:"body"`
	}
	Image, Video, Audio, Document, Sticker mediaObj
}

// Meta sends business-app replies and historical chats under different fields
// from ordinary inbound messages. Both use the original WhatsApp message ID.
func parseCoexistence(body []byte) ([]IncomingMessage, error) {
	var p struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Metadata struct {
						Business string `json:"display_phone_number"`
					}
					Echoes  []syncedMessage `json:"message_echoes"`
					History []struct {
						Threads []struct {
							ID       string
							Messages []syncedMessage
						}
					} `json:"history"`
				}
			}
		}
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	var out []IncomingMessage
	add := func(m syncedMessage, phone string, outgoing, history bool) {
		if phone == "" || m.ID == "" {
			return
		}
		im := IncomingMessage{From: phone, ID: m.ID, Type: m.Type, Outgoing: outgoing, History: history}
		if ts, err := strconv.ParseInt(m.Timestamp, 10, 64); err == nil {
			im.Timestamp = time.Unix(ts, 0).UTC()
		}
		var media mediaObj
		switch m.Type {
		case "text":
			im.Text = m.Text.Body
		case "image":
			media = m.Image
		case "video":
			media = m.Video
		case "audio":
			media = m.Audio
		case "document":
			media = m.Document
		case "sticker":
			media = m.Sticker
		default:
			im.Text = "[Mensaje sincronizado: " + m.Type + "]"
		}
		im.MediaID, im.MimeType = media.ID, media.MimeType
		if media.Caption != "" || media.Filename != "" {
			im.Text = strings.TrimSpace(media.Caption + " " + media.Filename)
		}
		out = append(out, im)
	}
	for _, e := range p.Entry {
		for _, ch := range e.Changes {
			v := ch.Value
			for _, m := range v.Echoes {
				add(m, m.To, true, false)
			}
			for _, h := range v.History {
				for _, th := range h.Threads {
					for _, m := range th.Messages {
						// The thread ID is the customer, regardless of direction.
						if th.ID == "" || m.From == "" {
							continue
						}
						add(m, th.ID, m.From != th.ID, true)
					}
				}
			}
		}
	}
	return out, nil
}
