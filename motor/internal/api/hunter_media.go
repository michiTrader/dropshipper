package api

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (s *Server) candidateMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	if r.Method == http.MethodGet {
		items, err := s.Store.ListCandidateMedia(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, items)
		return
	}
	const maxFile = 20 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxFile+(16<<10))
	parts, err := r.MultipartReader()
	if err != nil {
		writeErr(w, errors.New("selecciona un archivo"))
		return
	}
	part, err := parts.NextPart()
	if err != nil {
		writeErr(w, errors.New("selecciona un archivo"))
		return
	}
	defer part.Close()
	name := limitRunes(path.Base(strings.ReplaceAll(part.FileName(), "\\", "/")), 120)
	data, err := io.ReadAll(io.LimitReader(part, maxFile+1))
	if err != nil || len(data) > maxFile {
		writeErr(w, errors.New("el máximo por archivo es 20 MB"))
		return
	}
	mediaType := http.DetectContentType(data)
	switch mediaType {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "video/mp4", "video/webm":
	default:
		writeErr(w, errors.New("usa JPEG, PNG, WebP, GIF, MP4 o WebM"))
		return
	}
	item, err := s.Store.AddCandidateMedia(r.Context(), id, store.CandidateMedia{Name: name, MIME: mediaType}, data)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) candidateMediaFile(w http.ResponseWriter, r *http.Request) {
	candidate, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("media"), 10, 64)
	if err != nil {
		writeErr(w, errors.New("archivo inválido"))
		return
	}
	if r.Method == http.MethodDelete {
		if err := s.Store.DeleteCandidateMedia(r.Context(), candidate, id); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	item, data, err := s.Store.GetCandidateMedia(r.Context(), candidate, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	disposition := "inline"
	if r.URL.Query().Has("descargar") {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", item.MIME)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": item.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, item.Name, time.Time{}, bytes.NewReader(data))
}
