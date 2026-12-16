package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
)

func (c *Client) SendProductMedia(ctx context.Context, to, mime string, data []byte) (string, error) {
	kind, name := "image", "producto.jpg"
	switch mime {
	case "image/jpeg":
	case "image/png":
		name = "producto.png"
	case "video/mp4":
		kind, name = "video", "producto.mp4"
		var err error
		data, err = normalizeCloudVideo(ctx, data)
		if err != nil {
			return "", err
		}
	default:
		return "", errors.New("formato multimedia no admitido")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("messaging_product", "whatsapp"); err != nil {
		return "", err
	}
	part, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="file"; filename="` + name + `"`}, "Content-Type": {mime}})
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(c.PhoneNumberID+"/media"), &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("WhatsApp no aceptó el archivo (HTTP %d)", resp.StatusCode)
	}
	var uploaded struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&uploaded); err != nil || uploaded.ID == "" {
		return "", errors.New("WhatsApp no devolvió el ID del archivo")
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := c.post(ctx, c.PhoneNumberID+"/messages", map[string]any{"messaging_product": "whatsapp", "to": to, "type": kind, kind: map[string]string{"id": uploaded.ID}}, &out); err != nil {
		return "", err
	}
	if len(out.Messages) == 0 || out.Messages[0].ID == "" {
		return "", errors.New("WhatsApp no devolvió el ID del mensaje")
	}
	return out.Messages[0].ID, nil
}
