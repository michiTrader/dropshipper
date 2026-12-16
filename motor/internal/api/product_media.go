package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (s *Server) productMediaRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/materiales-producto/{sku}", s.productMediaList)
	api.HandleFunc("POST /api/materiales-producto/{sku}", s.newProductMedia)
	api.HandleFunc("GET /api/materiales-producto/{sku}/{id}", s.readProductMedia)
	api.HandleFunc("PUT /api/materiales-producto/{sku}/{id}", s.editProductMedia)
}

func (s *Server) productMediaList(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.ProductMediaList(r.Context(), r.PathValue("sku"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) newProductMedia(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"nombre"`
		Description string `json:"descripcion"`
		Data        []byte `json:"data"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 23<<20)
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, err)
		return
	}
	mime, err := chatMediaType(in.Data)
	if err != nil {
		writeErr(w, err)
		return
	}
	description := limitRunes(strings.TrimSpace(in.Description), 500)
	item := store.ProductMedia{Name: limitRunes(filepath.Base(in.Name), 120), MIME: mime, Description: description, Active: true}
	if err := s.Store.AddProductMedia(r.Context(), r.PathValue("sku"), item, in.Data); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, map[string]bool{"ok": true})
}

func (s *Server) readProductMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	m, data, err := s.Store.ReadProductMedia(r.Context(), r.PathValue("sku"), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", m.MIME)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, m.Name, time.Time{}, bytes.NewReader(data))
}

func (s *Server) editProductMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in struct {
		Description string `json:"descripcion"`
		Active      bool   `json:"activo"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Store.EditProductMedia(r.Context(), r.PathValue("sku"), id, limitRunes(strings.TrimSpace(in.Description), 500), in.Active); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
