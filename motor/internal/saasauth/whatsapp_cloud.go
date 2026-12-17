package saasauth

import (
	"errors"
	"net/http"

	"github.com/michiTrader/dropshipper/motor/internal/saascloud"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// ConfigureWhatsAppCloud enables a read-only provider check and encrypted
// credential configuration. Must be called before serving HTTP, only once.
func (s *Server) ConfigureWhatsAppCloud(key []byte, verifier saascloud.Verifier) error {
	if len(key) != 32 || verifier == nil || s.cloudVerifier != nil {
		return errors.New("configuración de WhatsApp inválida")
	}
	s.cloudKey = append([]byte(nil), key...)
	s.cloudVerifier = verifier
	return nil
}

type whatsappView struct {
	tenancy.WhatsAppConnection
	Cloud          *tenancy.WhatsAppCloudStatus `json:"api,omitempty"`
	WebAvailable   bool                         `json:"web_disponible"`
	CloudAvailable bool                         `json:"api_disponible"`
}

func (s *Server) whatsappView(r *http.Request, user, workspace string, c tenancy.WhatsAppConnection) (whatsappView, error) {
	v := whatsappView{WhatsAppConnection: c, WebAvailable: c.Channel == "web" && c.Status == "pending" && s.webLink != nil}
	if c.Channel == "cloud_api" && c.Status == "pending" {
		v.CloudAvailable = s.cloudVerifier != nil
		status, err := s.registry.GetWhatsAppCloudStatus(r.Context(), user, workspace, c.ID)
		if err != nil {
			return whatsappView{}, err
		}
		v.Cloud = &status
	}
	return v, nil
}

func (s *Server) verifyWhatsAppCloud(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	workspace, id := r.PathValue("id"), r.PathValue("connection")
	business, err := s.registry.Workspace(r.Context(), u.ID, workspace)
	if err != nil {
		whatsappError(w, err)
		return
	}
	if business.Role != "owner" {
		whatsappError(w, tenancy.ErrCatalogForbidden)
		return
	}
	c, err := s.registry.GetWhatsAppConnection(r.Context(), u.ID, workspace, id)
	if err != nil {
		whatsappError(w, err)
		return
	}
	if c.Channel != "cloud_api" || c.Status != "pending" {
		whatsappError(w, tenancy.ErrOperationInvalid)
		return
	}
	if s.cloudVerifier == nil {
		fail(w, http.StatusServiceUnavailable, "configuración de API aún no habilitada en el servidor")
		return
	}
	var in struct {
		PhoneID string `json:"phone_number_id"`
		Token   string `json:"access_token"`
	}
	if !readOperation(w, r, &in) {
		return
	}
	// This request only reads the provider number metadata. It never registers,
	// migrates, subscribes, connects a worker, or sends customer messages.
	if err = s.cloudVerifier.Verify(r.Context(), in.PhoneID, in.Token, c.Phone); err != nil {
		switch {
		case errors.Is(err, saascloud.ErrInvalidInput):
			fail(w, http.StatusBadRequest, "identificador o credencial inválidos")
		case errors.Is(err, saascloud.ErrPhoneMismatch):
			fail(w, http.StatusUnprocessableEntity, "el número devuelto por el proveedor no coincide")
		default:
			fail(w, http.StatusBadGateway, "no se pudo verificar el número con el proveedor")
		}
		return
	}
	status, err := s.registry.SaveVerifiedWhatsAppCloud(r.Context(), u.ID, workspace, id, in.PhoneID, c.Phone, in.Token, s.cloudKey)
	if err != nil {
		switch {
		case errors.Is(err, tenancy.ErrWhatsAppCloudConflict):
			fail(w, http.StatusConflict, "no se puede vincular esta identidad")
		case errors.Is(err, tenancy.ErrWhatsAppCloudUnavailable):
			fail(w, http.StatusServiceUnavailable, "almacén de credenciales no disponible")
		default:
			whatsappError(w, err)
		}
		return
	}
	sendJSON(w, http.StatusOK, status)
}
