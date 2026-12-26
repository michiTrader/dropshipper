//go:build linux

package main

import (
	"context"
	"errors"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/saasauth"
)

func configurePreview(ctx context.Context, service *saasauth.Server, raw string, auto bool) (func(), error) {
	// The executable is installed by the administrator, not chosen by the web.
	sup, err := motorpreview.NewSupervisor("/opt/dropshipper-auth/test-motor-worker")
	if err != nil {
		return nil, errors.New("trabajador sintético no disponible")
	}
	if err := service.ConfigurePrivatePilotPreview(ctx, sup, strings.Split(raw, ",")); err != nil {
		_ = sup.Close()
		return nil, err
	}
	if auto {
		if err := service.EnablePrivatePilotAutoPreview(sup); err != nil {
			_ = sup.Close()
			return nil, err
		}
	}
	return func() { _ = sup.Close() }, nil
}
