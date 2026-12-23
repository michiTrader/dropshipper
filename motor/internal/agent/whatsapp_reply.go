package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const greeting = `(?:hola(?:[ \t]+de[ \t]+nuevo)?|buenos[ \t]+d[ií]as|buenas(?:[ \t]+(?:tardes|noches))?)`

var repeatedGreeting = regexp.MustCompile(`(?im)^[ \t]*[¡¿]?(` + greeting + `)(?:[!,.:¡? \t]+|$)`)
var howAreYou = regexp.MustCompile(`(?i)^(?:c[oó]mo (?:est[aá]s?|va|vas)|qu[eé] tal)(?: (?:usted|todo))?$`)
var listWithQuestion = regexp.MustCompile(`^([^:\n]+:)\s+([^¿\n]+?)\s+(¿[^\n]+\?)$`)
var sentenceEnd = regexp.MustCompile(`[.!?][*_"»)]*[ \t]+`)
var abbreviation = regexp.MustCompile(`(?i)\b(?:sr|sra|dr|dra|aprox|ej|núm|tel|etc|cm|mm|kg)\.$`)
var availabilitySentence = regexp.MustCompile(`(?i)\b(?:stock|disponibilidad|existencias|inventario)\b`)

// naturalBubbles also handles prose when the model ignores blank-line separators.
// Keep amounts, address lines, order summaries and formatting intact.
func naturalBubbles(text string) []string {
	if strings.Contains(text, "\n") {
		return []string{text}
	}
	if match := listWithQuestion.FindStringSubmatch(text); len(match) == 4 {
		return match[1:]
	}
	if len(strings.Fields(text)) < 14 && !availabilitySentence.MatchString(text) {
		return []string{text}
	}
	var parts []string
	start := 0
	for _, boundary := range sentenceEnd.FindAllStringIndex(text, -1) {
		if len(parts) == 2 {
			break
		}
		end := boundary[1]
		left := strings.TrimSpace(text[start:end])
		right := text[end:]
		r, _ := utf8.DecodeRuneInString(right)
		if !unicode.IsUpper(r) && r != '¿' && r != '¡' {
			continue
		}
		if len(strings.Fields(left)) <= 2 || abbreviation.MatchString(left) ||
			strings.Count(left, "*")%2 != 0 || strings.Count(left, "_")%2 != 0 {
			continue
		}
		parts = append(parts, left)
		start = end
	}
	if tail := strings.TrimSpace(text[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func greetingContext(history []store.Message) (introduced, reopened bool, explicit string) {
	var first time.Time
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate {
			continue
		}
		if m.Direction != store.DirIn {
			break
		}
		first = m.CreatedAt
		body := m.Body
		if m.Kind == "audio" {
			body = m.Transcript
		}
		if match := repeatedGreeting.FindStringSubmatch(strings.TrimSpace(body)); explicit == "" && len(match) > 1 {
			explicit = strings.ToLower(match[1])
		}
	}
	colombia := time.FixedZone("Colombia", -5*60*60)
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Direction == store.DirOut && (m.Sender == store.SenderAI || m.Sender == store.SenderOwner) {
			introduced = true
			reopened = !first.IsZero() && !m.CreatedAt.IsZero() && first.After(m.CreatedAt) &&
				(first.Sub(m.CreatedAt) >= 4*time.Hour || first.In(colombia).Format("2006-01-02") != m.CreatedAt.In(colombia).Format("2006-01-02"))
			break
		}
	}
	return
}

func socialReply(turn, explicit string, m config.MensajesConf) string {
	turn = strings.Trim(strings.TrimSpace(turn), "¡!¿?., 👋😊")
	turn = strings.TrimSpace(repeatedGreeting.ReplaceAllString(turn, ""))
	// After removing the greeting, clean the punctuation it left behind so
	// "hola, ¿cómo estás?" is also recognized as a how-are-you.
	turn = strings.Trim(strings.TrimSpace(turn), "¡!¿?., 👋😊")
	if turn == "" && explicit != "" {
		return m.AyudaTexto()
	}
	if howAreYou.MatchString(turn) {
		return m.ComoEstasTexto()
	}
	return ""
}

var replyNumbers = regexp.MustCompile(`\d+(?:[.,:/-]\d+)*`)

func replyWordTarget(history []store.Message) int {
	words := 0
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Direction != store.DirIn {
			break
		}
		if m.Status == store.MsgLate {
			continue
		}
		if m.Kind == "audio" {
			words += len(strings.Fields(m.Transcript))
		} else {
			words += len(strings.Fields(m.Body))
		}
	}
	switch {
	case words <= 8:
		return 25
	case words <= 25:
		return 45
	default:
		return 75
	}
}

func (s *Seller) tightenReply(ctx context.Context, input []llm.Message, text string, target int) (string, llm.Usage) {
	words := len(strings.Fields(text))
	if words <= target {
		return text, llm.Usage{}
	}
	messages := append([]llm.Message(nil), input...)
	messages = append(messages, llm.Message{Role: "assistant", Content: text}, llm.Message{Role: "user", Content: fmt.Sprintf(
		"[Edición interna] Devuelve solo la respuesta para WhatsApp. Responde primero lo que el cliente pidió, con cortesía. Elimina el relleno, la promoción no pedida, los saludos repetidos y las preguntas innecesarias. Separa ideas distintas con una línea en blanco, especialmente precio y disponibilidad. Apunta a %d palabras. Si pidió detalle o hizo varias preguntas, responde todo lo necesario aunque tome más palabras. Conserva exactamente los datos relevantes, importes, condiciones, pasos obligatorios y advertencias. No agregues datos ni promesas.", target)})
	editCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	result, err := s.LLM.Complete(editCtx, llm.Request{Model: s.Model, Messages: messages, Temperature: s.Temperature, MaxTokens: 1200})
	if err == nil && len(result.Message.ToolCalls) == 0 {
		shorter := strings.TrimSpace(llm.StripThinking(result.Message.Content))
		if n := len(strings.Fields(shorter)); n > 0 && n < words && preservesReplyNumbers(text, shorter) {
			return shorter, result.Usage
		}
	}
	return text, result.Usage
}

func preservesReplyNumbers(original, shorter string) bool {
	numbers := make(map[string]bool)
	for _, n := range replyNumbers.FindAllString(original, -1) {
		numbers[n] = true
	}
	for _, n := range replyNumbers.FindAllString(shorter, -1) {
		if _, ok := numbers[n]; !ok {
			return false
		}
		numbers[n] = false
	}
	for _, missing := range numbers {
		if missing {
			return false
		}
	}
	return true
}

var personalDelivery = regexp.MustCompile(`(?i)\b(te l[oa]s?|se l[oa]s?) llevo\b`)

func sellerMessage(text string, n config.Negocio, continuing bool, explicit string) []string {
	text = strings.Join(SplitBubbles(text), "\n\n")
	text = personalDelivery.ReplaceAllString(text, "${1} envío")
	if text == "" {
		return nil
	}
	if n.Persona.Nombre != "" && n.NombreTienda != "" {
		intro := regexp.MustCompile(`(?im)^[ \t]*[¡¿]?(?:` + greeting + `[!,.:¡ \t]+)?soy[ \t]+` + regexp.QuoteMeta(n.Persona.Nombre) + `[ ,\t]+(?:del equipo de|asistente virtual de|de)[ \t]+(?:` + regexp.QuoteMeta(n.NombreTienda) + `|Aventura Store)[.!¡, \t😊👋✨🙌]*`)
		introduced := continuing
		text = intro.ReplaceAllStringFunc(text, func(string) string {
			if introduced {
				return ""
			}
			introduced = true
			return "Soy " + n.Persona.Nombre + ", asistente virtual de " + n.NombreTienda + ". "
		})
	}
	if n.Persona.Estilo.Emojis == "ninguno" {
		text = strings.TrimSpace(strings.Map(func(r rune) rune {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || r == 0xFE0F || r == 0x200D {
				return -1
			}
			return r
		}, text))
	}
	if continuing || explicit != "" {
		text = repeatedGreeting.ReplaceAllString(text, "")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		text = n.Mensajes.AyudaTexto()
	}
	parts := SplitBubbles(text)
	if len(parts) == 1 {
		parts = naturalBubbles(parts[0])
	}
	if len(parts) > 3 {
		parts = append(parts[:2], strings.Join(parts[2:], "\n\n"))
	}
	if explicit != "" {
		runes := []rune(explicit)
		parts[0] = "¡" + strings.ToUpper(string(runes[0])) + string(runes[1:]) + "! " + parts[0]
	}
	return parts
}
