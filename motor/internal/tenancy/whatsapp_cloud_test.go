package tenancy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWhatsAppCloudVault(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r.Close() }()
	// Simulate the existing v4 schema and create pending metadata.
	if _, err := r.db.Exec("DROP TABLE saas_whatsapp_cloud_credentials"); err != nil {
		t.Fatal(err)
	}
	user := func(subject string) User {
		t.Helper()
		u, err := r.ResolveGoogleIdentity(ctx, subject, subject+"@example.test", subject)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	a, b, outsider := user("owner-a"), user("owner-b"), user("outsider")
	workspace := func(owner User, name string) Workspace {
		t.Helper()
		w, err := r.CreateWorkspace(ctx, owner.ID, name, "mixed", "COP")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	wa, wb := workspace(a, "A"), workspace(b, "B")
	if _, err := r.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", wa.ID, b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	conn := func(u User, w Workspace, phone, channel string) WhatsAppConnection {
		t.Helper()
		c, err := r.SaveWhatsAppConnection(ctx, u.ID, w.ID, "", WhatsAppConnectionInput{Name: "Ventas", Phone: phone, Channel: channel})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	ca, cb := conn(a, wa, "+12025550101", "cloud_api"), conn(b, wb, "+12025550101", "cloud_api")
	cc := conn(b, wb, "+12025550102", "cloud_api")
	cweb := conn(a, wa, "+12025550103", "web")
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	k := bytes.Repeat([]byte{0x25}, 32)
	wrongK := bytes.Repeat([]byte{0x26}, 32)
	const token = "synthetic-token-A-do-not-persist-plaintext"
	const token2 = "synthetic-token-B-do-not-persist-plaintext"
	const provider = "12345678901"
	const otherProvider = "12345678902"
	wantErr := func(err, errorWant error) {
		t.Helper()
		if !errors.Is(err, errorWant) {
			t.Fatalf("expected %v, received %v", errorWant, err)
		}
		if err != nil && bytes.Contains([]byte(err.Error()), []byte(token)) {
			t.Fatal("token disclosed by error")
		}
	}
	save := func(u User, w Workspace, c WhatsAppConnection, id, phone, tok string, key []byte) error {
		t.Helper()
		_, err := r.SaveVerifiedWhatsAppCloud(ctx, u.ID, w.ID, c.ID, id, phone, tok, key)
		return err
	}
	if s, err := r.GetWhatsAppCloudStatus(ctx, a.ID, wa.ID, ca.ID); err != nil || s.Configured {
		t.Fatal("pending status unavailable after migration", err)
	}
	_, err = r.LoadWhatsAppCloudCredential(ctx, a.ID, wa.ID, ca.ID, k)
	wantErr(err, ErrNotFound)
	wantErr(save(b, wa, ca, provider, ca.Phone, token, k), ErrCatalogForbidden)
	wantErr(save(outsider, wa, ca, provider, ca.Phone, token, k), ErrNotFound)
	wantErr(save(b, wb, ca, provider, ca.Phone, token, k), ErrNotFound)
	wantErr(save(a, wa, cweb, provider, cweb.Phone, token, k), ErrOperationInvalid)
	wantErr(save(a, wa, ca, provider, cc.Phone, token, k), ErrOperationInvalid)
	wantErr(save(a, wa, ca, provider, ca.Phone, token, k[:31]), ErrOperationInvalid)
	wantErr(save(a, wa, ca, "0"+provider, ca.Phone, token, k), ErrOperationInvalid)
	wantErr(save(a, wa, ca, provider, ca.Phone, token+"\n", k), ErrOperationInvalid)
	wantErr(save(a, wa, ca, provider, ca.Phone, "", k), ErrOperationInvalid)
	if err := save(a, wa, ca, provider, ca.Phone, token, k); err != nil {
		t.Fatal(err)
	}
	if c, err := r.GetWhatsAppConnection(ctx, a.ID, wa.ID, ca.ID); err != nil || c.Status != "pending" {
		t.Fatal("verified credentials must not activate messaging", err)
	}
	for _, u := range []User{a, b} {
		s, err := r.GetWhatsAppCloudStatus(ctx, u.ID, wa.ID, ca.ID)
		if err != nil || !s.Configured || s.PhoneNumberID != provider || s.VerifiedAt <= 0 {
			t.Fatal("configured status missing", err)
		}
		raw, err := json.Marshal(s)
		if err != nil || bytes.Contains(raw, []byte(token)) || bytes.Contains(raw, []byte("token")) {
			t.Fatal("public status leaks token")
		}
	}
	_, err = r.GetWhatsAppCloudStatus(ctx, outsider.ID, wa.ID, ca.ID)
	wantErr(err, ErrNotFound)
	_, err = r.LoadWhatsAppCloudCredential(ctx, b.ID, wa.ID, ca.ID, k)
	wantErr(err, ErrCatalogForbidden)
	_, err = r.LoadWhatsAppCloudCredential(ctx, outsider.ID, wa.ID, ca.ID, k)
	wantErr(err, ErrNotFound)
	_, err = r.LoadWhatsAppCloudCredential(ctx, a.ID, wa.ID, ca.ID, wrongK)
	wantErr(err, ErrWhatsAppCloudUnavailable)
	wantErr(save(b, wb, cb, otherProvider, cb.Phone, token2, k), ErrWhatsAppCloudConflict)
	wantErr(save(b, wb, cc, provider, cc.Phone, token2, k), ErrWhatsAppCloudConflict)
	wantErr(save(a, wa, ca, otherProvider, ca.Phone, token2, k), ErrWhatsAppCloudConflict)
	if err := save(b, wb, cc, otherProvider, cc.Phone, token2, k); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}

	load := func(u User, w Workspace, c WhatsAppConnection, wantID, wantToken string) {
		t.Helper()
		got, err := r.LoadWhatsAppCloudCredential(ctx, u.ID, w.ID, c.ID, k)
		if err != nil || got.PhoneNumberID != wantID || got.AccessToken != wantToken {
			t.Fatal("incorrect credential or decryption failure", err)
		}
		data, err := json.Marshal(got)
		if err != nil || bytes.Contains(data, []byte(wantToken)) {
			t.Fatal("internal credential serializes token")
		}
	}
	load(a, wa, ca, provider, token)
	load(b, wb, cc, otherProvider, token2)
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		raw, err := os.ReadFile(file)
		if os.IsNotExist(err) && file != path {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(token)) || bytes.Contains(raw, []byte(token2)) {
			t.Fatal("plaintext credential in database artifacts")
		}
	}
	readCipher := func(w Workspace, c WhatsAppConnection) ([]byte, []byte) {
		t.Helper()
		var nonce, ct []byte
		if err := r.db.QueryRow("SELECT token_nonce,token_ciphertext FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", w.ID, c.ID).Scan(&nonce, &ct); err != nil {
			t.Fatal(err)
		}
		if len(nonce) != 12 || bytes.Contains(ct, []byte(token)) || bytes.Contains(ct, []byte(token2)) {
			t.Fatal("credential stored without proper encryption")
		}
		return nonce, ct
	}
	n1, ct1 := readCipher(wa, ca)
	if err := save(a, wa, ca, provider, ca.Phone, token, k); err != nil {
		t.Fatal(err)
	}
	n2, ct2 := readCipher(wa, ca)
	if bytes.Equal(n1, n2) || bytes.Equal(ct1, ct2) {
		t.Fatal("encryption nonce was reused")
	}
	if _, err := r.db.Exec("UPDATE saas_whatsapp_cloud_credentials SET token_nonce=?,token_ciphertext=? WHERE workspace_id=? AND connection_id=?", n2, ct2, wb.ID, cc.ID); err != nil {
		t.Fatal(err)
	}
	_, err = r.LoadWhatsAppCloudCredential(ctx, b.ID, wb.ID, cc.ID, k)
	wantErr(err, ErrWhatsAppCloudUnavailable)
	// Restore through fresh verification; changing key is not automatic.
	if err := save(b, wb, cc, otherProvider, cc.Phone, token2, k); err != nil {
		t.Fatal(err)
	}
	load(b, wb, cc, otherProvider, token2)
	// The provider ID is also authenticated by GCM independently of row context.
	if _, err := r.db.Exec("UPDATE saas_whatsapp_cloud_credentials SET provider_phone_id=? WHERE workspace_id=? AND connection_id=?", "99999999", wb.ID, cc.ID); err != nil {
		t.Fatal(err)
	}
	_, err = r.LoadWhatsAppCloudCredential(ctx, b.ID, wb.ID, cc.ID, k)
	wantErr(err, ErrWhatsAppCloudUnavailable)
	if _, err := r.db.Exec("UPDATE saas_whatsapp_cloud_credentials SET provider_phone_id=? WHERE workspace_id=? AND connection_id=?", otherProvider, wb.ID, cc.ID); err != nil {
		t.Fatal(err)
	}
	load(b, wb, cc, otherProvider, token2)
	if err := save(a, wa, ca, provider, ca.Phone, token2, k); err != nil {
		t.Fatal(err)
	}
	load(a, wa, ca, provider, token2)
	if err := r.DisableWhatsAppConnection(ctx, b.ID, wa.ID, ca.ID); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatal("member can disable", err)
	}
	if err := r.DisableWhatsAppConnection(ctx, a.ID, wa.ID, ca.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.DisableWhatsAppConnection(ctx, a.ID, wa.ID, ca.ID); err != nil {
		t.Fatal(err)
	}
	if s, err := r.GetWhatsAppCloudStatus(ctx, a.ID, wa.ID, ca.ID); err != nil || s.Configured {
		t.Fatal("disabled status retains claim", err)
	}
	_, err = r.LoadWhatsAppCloudCredential(ctx, a.ID, wa.ID, ca.ID, k)
	wantErr(err, ErrOperationInvalid)
	wantErr(save(a, wa, ca, provider, ca.Phone, token, k), ErrOperationInvalid)
	var count int
	if err := r.db.QueryRow("SELECT COUNT(*) FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", wa.ID, ca.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("disabled credential not removed", err)
	}
	if err := save(b, wb, cb, provider, cb.Phone, token, k); err != nil {
		t.Fatal("verified identity claim not released", err)
	}
	load(b, wb, cb, provider, token)
}
