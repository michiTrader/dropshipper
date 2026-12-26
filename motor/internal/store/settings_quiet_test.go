package store

import (
	"context"
	"testing"
)

func TestSetSettingQuietKeepsRevision(t *testing.T) {
	st, err := OpenPath(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SetSetting(ctx, "negocio", "{}"); err != nil {
		t.Fatal(err)
	}
	rev, err := st.SettingsRevision(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettingQuiet(ctx, "pedidos_anterior", "{}"); err != nil {
		t.Fatal(err)
	}
	want := "{\"formato\":\"pasos\"}"
	if err := st.SetSettingQuiet(ctx, "pedidos_anterior", want); err != nil {
		t.Fatal(err)
	}
	after, err := st.SettingsRevision(ctx)
	if err != nil || after != rev {
		t.Fatalf("la revisión cambió: %d → %d (%v)", rev, after, err)
	}
	got, err := st.GetSetting(ctx, "pedidos_anterior")
	if err != nil || got != want {
		t.Fatalf("valor guardado: %q %v", got, err)
	}
}
