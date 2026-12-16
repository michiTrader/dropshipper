package convo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/agent"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (e *Engine) deliverProductAttachment(ctx context.Context, c store.Contact, replyTo int64, a agent.ProductAttachment) bool {
	gate := e.lockFor("\x00" + c.Phone)
	gate.Lock()
	defer gate.Unlock()
	current, err := e.Store.GetContact(ctx, c.Phone)
	if err != nil || current.AIPaused {
		return false
	}
	asset, data, err := e.Store.ReadProductMedia(ctx, a.SKU, a.ID)
	if err != nil || !asset.Active {
		return false
	}
	_, err = e.deliverAttachment(ctx, c, store.SenderAI, replyTo, asset.Name, fmt.Sprintf("producto:%s:%d", a.SKU, a.ID), asset.MIME, data)
	return err == nil
}

func (e *Engine) OwnerSendAttachment(ctx context.Context, phone, dir, name, mime string, data []byte) error {
	c, err := e.Store.GetContact(ctx, phone)
	if err != nil {
		return err
	}
	if !c.Simulated && !e.waReady() {
		return errors.New("WhatsApp no está disponible para enviar el archivo")
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "video/mp4": ".mp4"}[mime]
	if ext == "" {
		return errors.New("formato de archivo no admitido")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "adjunto-*"+ext)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if !c.AIPaused {
		if err := e.SetPaused(ctx, phone, true); err != nil {
			return err
		}
	}
	gate := e.lockFor("\x00" + phone)
	gate.Lock()
	defer gate.Unlock()
	current, err := e.Store.GetContact(ctx, phone)
	if err != nil {
		return err
	}
	if !current.AIPaused {
		return errors.New("el chat volvió a modo automático; toma el chat para enviar el archivo")
	}
	id, err := e.deliverAttachment(ctx, current, store.SenderOwner, 0, name, filepath.Base(f.Name()), mime, data)
	keep = id != 0
	return err
}

func (e *Engine) deliverAttachment(ctx context.Context, c store.Contact, sender string, replyTo int64, name, path, mime string, data []byte) (int64, error) {
	channel, available := e.WA.(interface {
		SendProductMedia(context.Context, string, string, []byte) (string, error)
	})
	if !c.Simulated && (!available || !e.waReady()) {
		return 0, errors.New("WhatsApp no está disponible para enviar el archivo")
	}
	kind := strings.SplitN(mime, "/", 2)[0]
	m, err := e.Store.AddMessage(ctx, store.Message{Phone: c.Phone, Direction: store.DirOut, Sender: sender, Kind: kind, Body: name, MediaPath: path, ReplyToID: replyTo, Status: "pendiente_envio"})
	if err != nil {
		return 0, err
	}
	defer e.Events.Publish(Event{Type: "mensaje", Phone: c.Phone, ID: m.ID})
	if c.Simulated {
		return m.ID, e.Store.SetMessageWAID(ctx, m.ID, "", "simulado")
	}
	id, err := channel.SendProductMedia(ctx, c.Phone, mime, data)
	if err != nil {
		_ = e.Store.SetMessageWAID(context.WithoutCancel(ctx), m.ID, "", "fallido")
		e.Log.Printf("no se pudo enviar el adjunto %d: %v", m.ID, err)
		return m.ID, err
	}
	return m.ID, e.Store.SetMessageWAID(context.WithoutCancel(ctx), m.ID, id, "enviado")
}
