package tenancy

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

var (
	// ErrWhatsAppCloudConflict deliberately does not reveal whether a number
	// or provider ID belongs to another workspace.
	ErrWhatsAppCloudConflict    = errors.New("no se puede vincular esta identidad")
	ErrWhatsAppCloudUnavailable = errors.New("la configuración de WhatsApp no está disponible")
)

// WhatsAppCloudStatus contains no credential material. Configured only means
// that the credential was verified in the past, not that messages can flow.
type WhatsAppCloudStatus struct {
	Configured    bool   `json:"configurado"`
	PhoneNumberID string `json:"phone_number_id,omitempty"`
	VerifiedAt    int64  `json:"verificado_en,omitempty"`
}

// WhatsAppCloudCredential is intended exclusively for server-internal use.
// Even accidental JSON encoding of this result will not reveal a token.
type WhatsAppCloudCredential struct {
	PhoneNumberID string
	AccessToken   string `json:"-"`
}

const cloudDomain = "dropshipper.saas.whatsapp.cloud.v1"

func validCloudID(id string) bool {
	if len(id) < 1 || len(id) > 64 || id[0] < '1' || id[0] > '9' {
		return false
	}
	for i := 1; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

func validCloudToken(token string) bool {
	if len(token) < 1 || len(token) > 16384 {
		return false
	}
	for i := range len(token) {
		if token[i] < 0x21 || token[i] > 0x7e {
			return false
		}
	}
	return true
}

// Binding the provider identity and connection to the ciphertext prevents
// transplanting a credential between connections, even with DB write access.
func cloudAAD(workspaceID, connectionID, providerPhoneID, verifiedPhone string) []byte {
	var b bytes.Buffer
	for _, s := range []string{cloudDomain, workspaceID, connectionID, providerPhoneID, verifiedPhone} {
		// Length prefix unambiguously separates arbitrary identifiers.
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	return b.Bytes()
}

func cloudGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, ErrOperationInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrWhatsAppCloudUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrWhatsAppCloudUnavailable
	}
	return gcm, nil
}

func (r *Registry) cloudConnection(ctx context.Context, tx *sql.Tx, userID, workspaceID, connectionID string, write bool) (WhatsAppConnection, error) {
	if _, err := catalogWorkspace(ctx, tx, userID, workspaceID, write); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrCatalogForbidden) {
			return WhatsAppConnection{}, err
		}
		return WhatsAppConnection{}, ErrWhatsAppCloudUnavailable
	}
	c, err := scanWhatsAppConnection(tx.QueryRowContext(ctx, "SELECT "+whatsappColumns+" FROM saas_whatsapp_connections WHERE workspace_id=? AND id=?", workspaceID, connectionID))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return WhatsAppConnection{}, ErrWhatsAppCloudUnavailable
	}
	return c, err
}

// SaveVerifiedWhatsAppCloud is an internal-only operation. Callers MUST
// first prove the token can access the provider phone ID and read its phone
// from the provider; this method then checks the canonical phone against
// immutable metadata, enforces exclusivity and stores encrypted credentials.
// The service must keep a stable 32-byte key; automatic key rotation is not
// supported. Lost or changed keys cannot recover previously encrypted tokens.
func (r *Registry) SaveVerifiedWhatsAppCloud(ctx context.Context, userID, workspaceID, connectionID, providerPhoneID, verifiedPhone, accessToken string, key []byte) (WhatsAppCloudStatus, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	defer tx.Rollback()
	c, err := r.cloudConnection(ctx, tx, userID, workspaceID, connectionID, true)
	if err != nil {
		return WhatsAppCloudStatus{}, err
	}
	if c.Status != "pending" || c.Channel != "cloud_api" || c.Phone != verifiedPhone || !validCloudID(providerPhoneID) || !validCloudToken(accessToken) {
		return WhatsAppCloudStatus{}, ErrOperationInvalid
	}
	gcm, err := cloudGCM(key)
	if err != nil {
		return WhatsAppCloudStatus{}, err
	}
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT provider_phone_id FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", workspaceID, connectionID).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	refreshing := err == nil
	if refreshing && existing != providerPhoneID {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudConflict
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	ciphertext := gcm.Seal(nil, nonce, []byte(accessToken), cloudAAD(workspaceID, connectionID, providerPhoneID, verifiedPhone))
	stamp := time.Now().Unix()
	var result sql.Result
	if refreshing {
		result, err = tx.ExecContext(ctx, "UPDATE saas_whatsapp_cloud_credentials SET token_nonce=?,token_ciphertext=?,verified_at=? WHERE workspace_id=? AND connection_id=? AND provider_phone_id=? AND verified_phone=?", nonce, ciphertext, stamp, workspaceID, connectionID, providerPhoneID, verifiedPhone)
	} else {
		result, err = tx.ExecContext(ctx, "INSERT INTO saas_whatsapp_cloud_credentials(workspace_id,connection_id,provider_phone_id,verified_phone,token_nonce,token_ciphertext,verified_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", workspaceID, connectionID, providerPhoneID, verifiedPhone, nonce, ciphertext, stamp)
	}
	if err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	n, err := result.RowsAffected()
	if err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	if n != 1 {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudConflict
	}
	if err := tx.Commit(); err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	return WhatsAppCloudStatus{Configured: true, PhoneNumberID: providerPhoneID, VerifiedAt: stamp}, nil
}

func (r *Registry) GetWhatsAppCloudStatus(ctx context.Context, userID, workspaceID, connectionID string) (WhatsAppCloudStatus, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	defer tx.Rollback()
	c, err := r.cloudConnection(ctx, tx, userID, workspaceID, connectionID, false)
	if err != nil {
		return WhatsAppCloudStatus{}, err
	}
	if c.Channel != "cloud_api" || c.Status != "pending" {
		if err := tx.Commit(); err != nil {
			return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
		}
		return WhatsAppCloudStatus{}, nil
	}
	var s WhatsAppCloudStatus
	var phone string
	err = tx.QueryRowContext(ctx, "SELECT provider_phone_id,verified_phone,verified_at FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", workspaceID, connectionID).Scan(&s.PhoneNumberID, &phone, &s.VerifiedAt)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
		}
		return WhatsAppCloudStatus{}, nil
	}
	if err != nil || phone != c.Phone || !validCloudID(s.PhoneNumberID) || s.VerifiedAt <= 0 {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	s.Configured = true
	if err := tx.Commit(); err != nil {
		return WhatsAppCloudStatus{}, ErrWhatsAppCloudUnavailable
	}
	return s, nil
}

// LoadWhatsAppCloudCredential is only for trusted server-side callers. Never
// expose it as an HTTP route or include the returned token in logs or errors.
func (r *Registry) LoadWhatsAppCloudCredential(ctx context.Context, userID, workspaceID, connectionID string, key []byte) (WhatsAppCloudCredential, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WhatsAppCloudCredential{}, ErrWhatsAppCloudUnavailable
	}
	defer tx.Rollback()
	c, err := r.cloudConnection(ctx, tx, userID, workspaceID, connectionID, true)
	if err != nil {
		return WhatsAppCloudCredential{}, err
	}
	if c.Status != "pending" || c.Channel != "cloud_api" {
		return WhatsAppCloudCredential{}, ErrOperationInvalid
	}
	gcm, err := cloudGCM(key)
	if err != nil {
		return WhatsAppCloudCredential{}, err
	}
	var id, phone string
	var nonce, ciphertext []byte
	err = tx.QueryRowContext(ctx, "SELECT provider_phone_id,verified_phone,token_nonce,token_ciphertext FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", workspaceID, connectionID).Scan(&id, &phone, &nonce, &ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return WhatsAppCloudCredential{}, ErrNotFound
	}
	if err != nil || !validCloudID(id) || phone != c.Phone || len(nonce) != gcm.NonceSize() || len(ciphertext) < gcm.Overhead()+1 || len(ciphertext) > 16384+gcm.Overhead() {
		return WhatsAppCloudCredential{}, ErrWhatsAppCloudUnavailable
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, cloudAAD(workspaceID, connectionID, id, phone))
	if err != nil {
		return WhatsAppCloudCredential{}, ErrWhatsAppCloudUnavailable
	}
	defer clear(plain)
	if !validCloudToken(string(plain)) {
		return WhatsAppCloudCredential{}, ErrWhatsAppCloudUnavailable
	}
	if err := tx.Commit(); err != nil {
		return WhatsAppCloudCredential{}, ErrWhatsAppCloudUnavailable
	}
	return WhatsAppCloudCredential{PhoneNumberID: id, AccessToken: string(plain)}, nil
}
