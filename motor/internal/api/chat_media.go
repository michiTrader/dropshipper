package api

import (
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxChatVideo = 16_000_000

func chatMediaType(data []byte) (string, error) {
	mime := http.DetectContentType(data)
	if (mime != "image/jpeg" && mime != "image/png" && mime != "video/mp4") || len(data) > maxChatVideo || (strings.HasPrefix(mime, "image/") && len(data) > 5_000_000) {
		return "", errors.New("adjunta una imagen JPEG o PNG de hasta 5 MB, o un video MP4 de hasta 16 MB")
	}
	return mime, nil
}

func (s *Server) ownerSendAttachment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxChatVideo+64*1024)
	defer r.Body.Close()
	reader, err := r.MultipartReader()
	if err != nil {
		writeErr(w, errors.New("adjunta un archivo para enviar"))
		return
	}
	file, err := reader.NextPart()
	if err != nil || file.FormName() != "archivo" || file.FileName() == "" {
		writeErr(w, errors.New("adjunta un archivo para enviar"))
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxChatVideo+1))
	if err != nil {
		writeErr(w, errors.New("no se pudo leer el archivo adjunto"))
		return
	}
	mime, err := chatMediaType(data)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Engine.OwnerSendAttachment(r.Context(), r.PathValue("phone"), s.MediaDir, limitRunes(file.FileName(), 120), mime, data); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}
