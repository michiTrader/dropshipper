//go:build linux

package motorpreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

type panelResponse struct {
	Worker string               `json:"worker"`
	Panel  store.TestMotorPanel `json:"panel"`
}

func validPanel(p store.TestMotorPanel) bool {
	if !validOverview(p.Overview) || p.Products == nil || p.Contacts == nil || p.Messages == nil || p.Orders == nil || len(p.Products) > 50 || len(p.Contacts) > 50 || len(p.Messages) > 100 || len(p.Orders) > 50 {
		return false
	}
	seen := map[int]bool{}
	for _, c := range p.Contacts {
		if c.ID < 1 || c.ID > 50 || seen[c.ID] {
			return false
		}
		seen[c.ID] = true
	}
	for _, m := range p.Messages {
		if !seen[m.Contact] || len(m.Text) > 2000 {
			return false
		}
	}
	return true
}

func ReadPanel(ctx context.Context, socket, expectedID string) (store.TestMotorPanel, error) {
	var zero store.TestMotorPanel
	raw, err := readRaw(ctx, socket, expectedID, panelEndpoint, 512*1024)
	if err != nil {
		return zero, err
	}
	var resp struct {
		Worker string                `json:"worker"`
		Panel  *store.TestMotorPanel `json:"panel"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(&resp); err != nil || d.Decode(new(any)) != io.EOF || resp.Worker != expectedID || resp.Panel == nil || !validPanel(*resp.Panel) {
		return zero, errors.New("invalid panel snapshot or worker identity")
	}
	return *resp.Panel, nil
}
