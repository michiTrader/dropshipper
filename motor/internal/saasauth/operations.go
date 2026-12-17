package saasauth

import (
	"encoding/json"
	"errors"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	"io"
	"net/http"
	"strconv"
)

func operationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenancy.ErrNotFound):
		fail(w, 404, "negocio o recurso no encontrado")
	case errors.Is(err, tenancy.ErrOperationInvalid):
		fail(w, 400, "datos de la operación inválidos")
	case errors.Is(err, tenancy.ErrDraftConflict):
		fail(w, 409, "solicitud ya utilizada con otros datos")
	case errors.Is(err, tenancy.ErrCatalogForbidden):
		fail(w, 403, "solo el propietario puede modificar los datos")
	default:
		fail(w, 500, "no se pudo completar la operación")
	}
}
func readOperation(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil || d.Decode(new(any)) != io.EOF {
		operationError(w, tenancy.ErrOperationInvalid)
		return false
	}
	return true
}
func operationPage(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	limit, offset := 50, 0
	var err error
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil {
			operationError(w, tenancy.ErrOperationInvalid)
			return 0, 0, false
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil {
			operationError(w, tenancy.ErrOperationInvalid)
			return 0, 0, false
		}
	}
	return limit, offset, true
}
func (s *Server) listCustomers(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset, ok := operationPage(w, r)
	if !ok {
		return
	}
	out, err := s.registry.ListCustomers(r.Context(), u.ID, r.PathValue("id"), limit, offset)
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 200, out)
}
func (s *Server) getCustomer(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	out, err := s.registry.GetCustomer(r.Context(), u.ID, r.PathValue("id"), r.PathValue("customer"))
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 200, out)
}
func (s *Server) saveCustomer(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in tenancy.CustomerInput
	if !readOperation(w, r, &in) {
		return
	}
	out, err := s.registry.SaveCustomer(r.Context(), u.ID, r.PathValue("id"), r.PathValue("customer"), in)
	if err != nil {
		operationError(w, err)
		return
	}
	code := 200
	if r.Method == http.MethodPost {
		code = 201
	}
	sendJSON(w, code, out)
}
func (s *Server) archiveCustomer(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if err := s.registry.ArchiveCustomer(r.Context(), u.ID, r.PathValue("id"), r.PathValue("customer")); err != nil {
		operationError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) createDraftOrder(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in tenancy.DraftOrderInput
	if !readOperation(w, r, &in) {
		return
	}
	out, err := s.registry.CreateDraftOrder(r.Context(), u.ID, r.PathValue("id"), in)
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 201, out)
}
func (s *Server) listDraftOrders(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset, ok := operationPage(w, r)
	if !ok {
		return
	}
	out, err := s.registry.ListDraftOrders(r.Context(), u.ID, r.PathValue("id"), limit, offset)
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 200, out)
}
func (s *Server) getDraftOrder(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	out, err := s.registry.GetDraftOrder(r.Context(), u.ID, r.PathValue("id"), r.PathValue("order"))
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 200, out)
}
