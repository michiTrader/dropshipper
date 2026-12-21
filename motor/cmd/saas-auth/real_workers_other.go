//go:build !linux

package main

import (
	"context"
	"errors"

	"github.com/michiTrader/dropshipper/motor/internal/saasauth"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func configureRealWorkers(context.Context, *saasauth.Server, *tenancy.Registry, string) error {
	return errors.New("Motor real aislado requiere Linux")
}
