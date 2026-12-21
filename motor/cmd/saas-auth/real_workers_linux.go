//go:build linux

package main

import (
	"context"
	"errors"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/saasauth"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// Explicit deployment-only allowlist; a reservation is inert until configured.
// No process starts or network connection is opened while loading readers.
func configureRealWorkers(ctx context.Context, service *saasauth.Server, registry *tenancy.Registry, raw string) error {
	readers, err := realWorkerReaders(ctx, raw, registry.IsRealMotorReserved, realworker.LoadBrokerCredential)
	if err != nil {
		return err
	}
	return service.ConfigureRealMotorReaders(readers)
}

func realWorkerReaders(ctx context.Context, raw string, reserved func(context.Context, string) (bool, error), load func(string) (string, error)) (map[string]saasauth.RealMotorReader, error) {
	ids := strings.Split(raw, ",")
	if len(ids) > 64 {
		return nil, errors.New("demasiados lectores de Motor aislado")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !realworker.ValidReservationID(id) || seen[id] {
			return nil, errors.New("lista de workers reales inválida")
		}
		seen[id] = true
		ok, err := reserved(ctx, id)
		if err != nil || !ok {
			return nil, errors.New("worker real sin reserva autorizada")
		}
	}
	readers := make(map[string]saasauth.RealMotorReader, len(ids))
	keys := make(map[string]bool, len(ids))
	for _, id := range ids {
		key, err := load(id)
		if err != nil || realworker.ValidateKey(key) != nil || keys[key] {
			return nil, errors.New("credenciales de Motor aislado inválidas o compartidas")
		}
		keys[key] = true
		readers[id] = func(ctx context.Context) (realworker.Snapshot, error) {
			return realworker.ReadOverview(ctx, id, key)
		}
	}
	return readers, nil
}
