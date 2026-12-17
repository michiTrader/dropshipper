package saasauth

import (
	"encoding/json"
	"errors"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	"io"
	"net/http"
	"strconv"
)

func catalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tenancy.ErrNotFound):
		fail(w, 404, "negocio o artículo no encontrado")
	case errors.Is(err, tenancy.ErrCatalogInvalid):
		fail(w, 400, "datos del catálogo inválidos")
	case errors.Is(err, tenancy.ErrCatalogForbidden):
		fail(w, 403, "solo el propietario puede modificar el catálogo")
	default:
		fail(w, 500, "no se pudo completar la operación")
	}
}
func (s *Server) listCatalog(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit, offset := 50, 0
	var err error
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil {
			catalogError(w, tenancy.ErrCatalogInvalid)
			return
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil {
			catalogError(w, tenancy.ErrCatalogInvalid)
			return
		}
	}
	items, err := s.registry.ListCatalog(r.Context(), u.ID, r.PathValue("id"), limit, offset)
	if err != nil {
		catalogError(w, err)
		return
	}
	sendJSON(w, 200, items)
}
func (s *Server) getCatalog(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	i, err := s.registry.GetCatalog(r.Context(), u.ID, r.PathValue("id"), r.PathValue("item"))
	if err != nil {
		catalogError(w, err)
		return
	}
	sendJSON(w, 200, i)
}
func (s *Server) saveCatalog(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var in tenancy.CatalogInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil || d.Decode(new(any)) != io.EOF {
		catalogError(w, tenancy.ErrCatalogInvalid)
		return
	}
	i, err := s.registry.SaveCatalog(r.Context(), u.ID, r.PathValue("id"), r.PathValue("item"), in)
	if err != nil {
		catalogError(w, err)
		return
	}
	code := 200
	if r.Method == http.MethodPost {
		code = 201
	}
	sendJSON(w, code, i)
}
func (s *Server) archiveCatalog(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if err := s.registry.ArchiveCatalog(r.Context(), u.ID, r.PathValue("id"), r.PathValue("item")); err != nil {
		catalogError(w, err)
		return
	}
	w.WriteHeader(204)
}
