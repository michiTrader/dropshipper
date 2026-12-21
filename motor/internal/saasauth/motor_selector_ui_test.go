package saasauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestMotorSelectorDOM(t *testing.T) {
	if os.Getenv("DS_DOM_TEST") != "1" {
		t.Skip("set DS_DOM_TEST=1 with jsdom")
	}
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	u, err := reg.ResolveGoogleIdentity(ctx, "selector-test", "selector@example.test", "Selector")
	if err != nil {
		t.Fatal(err)
	}
	readers := map[string]TestMotorReader{}
	panels := map[string]TestPanelReader{}
	for _, fixture := range []struct {
		name     string
		count    int64
		assigned bool
	}{
		{"Alfa", 1, true}, {"Beta", 3, true}, {"Sin instancia", 0, false}, {"No disponible", 0, true},
	} {
		w, e := reg.CreateWorkspace(ctx, u.ID, fixture.name, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		if !fixture.assigned {
			continue
		}
		id, e := reg.ReserveTestMotor(ctx, w.ID)
		if e != nil {
			t.Fatal(e)
		}
		if fixture.count == 0 {
			continue
		}
		st, e := store.Open(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { st.Close() })
		for i := int64(0); i < fixture.count; i++ {
			phone := string(rune('a' + i))
			if _, e = st.EnsureContact(ctx, phone, "Contacto sintetico", true); e != nil {
				t.Fatal(e)
			}
			if _, e = st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: fixture.name + " <img src=x onerror=alert(1)>"}); e != nil {
				t.Fatal(e)
			}
		}
		readers[id] = func(ctx context.Context) (store.TestMotorOverview, error) { return st.ReadTestMotorOverview(ctx) }
		panels[id] = st.ReadTestMotorPanel
	}
	secret, err := reg.IssueSession(ctx, u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var handler http.Handler
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	ts.StartTLS()
	defer ts.Close()
	s, err := New(ts.URL, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureTestMotorReaders(readers); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureTestPanelReaders(panels); err != nil {
		t.Fatal(err)
	}
	handler = s.Handler()
	cmd := exec.CommandContext(ctx, "node", "testdata/motor-selector-dom.cjs")
	cmd.Env = append(os.Environ(), "DS_TEST_ORIGIN="+ts.URL, "DS_TEST_SESSION="+secret)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("selector browser: %v\n%s", err, output)
	}
	t.Log(string(output))
}
