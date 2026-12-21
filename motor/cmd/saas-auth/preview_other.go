//go:build !linux

package main

import (
	"context"
	"errors"

	"github.com/michiTrader/dropshipper/motor/internal/saasauth"
)

func configurePreview(context.Context, *saasauth.Server, string, bool) (func(), error) {
	return nil, errors.New("vista sintética requiere Linux")
}
