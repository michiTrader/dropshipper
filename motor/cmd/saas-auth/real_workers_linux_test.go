//go:build linux

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRealWorkerReaderConfiguration(t *testing.T) {
	a, b := strings.Repeat("A", 43), strings.Repeat("B", 43)
	ctx := t.Context()
	reserved := func(_ context.Context, id string) (bool, error) { return id == a || id == b, nil }
	loads := 0
	load := func(id string) (string, error) {
		loads++
		if id == a {
			return strings.Repeat("ab", 32), nil
		}
		return strings.Repeat("cd", 32), nil
	}
	for _, raw := range []string{"", a + "," + a, a + ",", a + ",bad", a + "," + strings.Repeat("C", 43)} {
		loads = 0
		if got, err := realWorkerReaders(ctx, raw, reserved, load); err == nil || got != nil || loads != 0 {
			t.Fatal("accepted untrusted configuration or read premature key", raw)
		}
	}
	got, err := realWorkerReaders(ctx, a+","+b, reserved, load)
	if err != nil || len(got) != 2 || got[a] == nil || got[b] == nil {
		t.Fatal("valid configuration rejected", err)
	}
	for _, badLoad := range []func(string) (string, error){
		func(string) (string, error) { return strings.Repeat("ab", 32), nil },
		func(string) (string, error) { return "bad", nil },
		func(string) (string, error) { return "", errors.New("missing") },
	} {
		if got, err := realWorkerReaders(ctx, a+","+b, reserved, badLoad); err == nil || got != nil {
			t.Fatal("bad key configuration accepted")
		}
	}
}
