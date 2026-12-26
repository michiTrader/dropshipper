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
	keys, err := realWorkerKeys(ctx, raw, registry.IsRealMotorReserved, realworker.LoadBrokerCredential)
	if err != nil {
		return err
	}
	readers := makeReaders(keys)
	if err := service.ConfigureRealMotorReaders(readers); err != nil {
		return err
	}
	ops := map[string]saasauth.RealMotorOperations{}
	for id, key := range keys {
		ops[id] = saasauth.RealMotorOperations{
			Catalog: func(c context.Context, n int) (realworker.CatalogSnapshot, error) {
				return realworker.ReadCatalog(c, id, key, n)
			},
			Contacts: func(c context.Context, n int, a bool) (realworker.ContactsSnapshot, error) {
				return realworker.ReadContacts(c, id, key, n, a)
			},
			Conversation: func(c context.Context, p string, b int64) (realworker.ConversationSnapshot, error) {
				return realworker.ReadConversation(c, id, key, p, b)
			},
			SetActive: func(c context.Context, sku string, a bool) (realworker.ProductActiveSnapshot, error) {
				return realworker.SetProductActive(c, id, key, sku, a)
			},
		}
	}
	return service.ConfigureRealMotorOperations(ops)
}

func realWorkerReaders(ctx context.Context, raw string, reserved func(context.Context, string) (bool, error), load func(string) (string, error)) (map[string]saasauth.RealMotorReader, error) {
	keys, err := realWorkerKeys(ctx, raw, reserved, load)
	if err != nil {
		return nil, err
	}
	return makeReaders(keys), nil
}
func realWorkerKeys(ctx context.Context, raw string, reserved func(context.Context, string) (bool, error), load func(string) (string, error)) (map[string]string, error) {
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
	workerKeys := make(map[string]string, len(ids))
	keys := make(map[string]bool, len(ids))
	for _, id := range ids {
		key, err := load(id)
		if err != nil || realworker.ValidateKey(key) != nil || keys[key] {
			return nil, errors.New("credenciales de Motor aislado inválidas o compartidas")
		}
		keys[key] = true
		workerKeys[id] = key
	}
	return workerKeys, nil
}
func makeReaders(keys map[string]string) map[string]saasauth.RealMotorReader {
	readers := make(map[string]saasauth.RealMotorReader, len(keys))
	for id, key := range keys {
		readers[id] = func(ctx context.Context) (realworker.Snapshot, error) { return realworker.ReadOverview(ctx, id, key) }
	}
	return readers
}
