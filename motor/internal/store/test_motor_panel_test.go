package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSyntheticPanelSnapshot(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	if err = st.SaveProductRow(ctx, ProductRow{SKU: "sku-a", Data: `{"nombre":"Fixture product","raw_secret":"never-return"}`, Active: true}); err != nil {
		t.Fatal(err)
	}
	if err = st.SaveProductRow(ctx, ProductRow{SKU: "sku-b", Data: `{"nombre":{"secret":"never-return"}}`, Active: false}); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		phone, name string
		sim         bool
	}{{"private-phone-1", "Synthetic contact", true}, {"private-phone-2", "Real excluded", false}} {
		if _, err = st.EnsureContact(ctx, fixture.phone, fixture.name, fixture.sim); err != nil {
			t.Fatal(err)
		}
		if _, err = st.AddMessage(ctx, Message{Phone: fixture.phone, Direction: DirIn, Sender: SenderCustomer, Kind: "text", Body: strings.Repeat("x", 600), MediaPath: "private-path"}); err != nil {
			t.Fatal(err)
		}
		if _, err = st.SaveOrder(ctx, Order{Phone: fixture.phone, ProductSKU: "sku-a", ProductName: "Fixture product", Status: OrderDraft, Units: 1, CustomerName: "never-return"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.ReadTestMotorPanel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Products) != 2 || len(got.Contacts) != 1 || len(got.Messages) != 1 || len(got.Orders) != 1 || len(got.Messages[0].Text) != 500 || got.Messages[0].Contact != got.Contacts[0].ID {
		t.Fatalf("bad snapshot %+v", got)
	}
	raw, _ := json.Marshal(got)
	for _, secret := range []string{"never-return", "private-phone", "private-path", "Real excluded"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("leaked private field", secret)
		}
	}
}
