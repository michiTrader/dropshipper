package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

const MaxAudioBytes = 25_000_000

// Speech sends one voice note to the official transcription endpoint.
func Speech(ctx context.Context, transport *http.Client, provider, key, extension string, audio io.Reader) (string, error) {
	endpoint, model, limit := "https://api.openai.com/v1/audio/transcriptions", "gpt-transcribe", MaxAudioBytes
	switch provider {
	case "openai":
	case "deepseek":
		endpoint, model, limit = "https://api.deepseek.com/v1/tools/asr", "", 8<<20
		if extension != ".ogg" && extension != ".wav" {
			return "", errors.New("DeepSeek requiere Ogg Opus o WAV PCM")
		}
	default:
		return "", errors.New("proveedor de transcripción no admitido")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if model != "" {
		if err := form.WriteField("model", model); err != nil {
			return "", err
		}
	}
	file, err := form.CreateFormFile("file", "nota-de-voz"+extension)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(file, io.LimitReader(audio, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if n == 0 || n > int64(limit) {
		return "", errors.New("el audio está vacío o excede el límite del proveedor")
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := transport.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("la transcripción devolvió HTTP %d", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Text), nil
}
