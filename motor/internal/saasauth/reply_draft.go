package saasauth

import (
	"encoding/json"
	"io"
	"net/http"
)

func (s *Server) replyDraft(w http.ResponseWriter, r *http.Request) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var text *string
	if r.Method == http.MethodPut {
		var in struct {
			Text *string `json:"texto"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.Text == nil {
			fail(w, 400, "solicitud inválida")
			return
		}
		text = in.Text
	}
	result, err := s.registry.ReplyDraft(r.Context(), u.ID, r.PathValue("id"), r.PathValue("conversation"), text, r.Method == http.MethodDelete)
	if err != nil {
		operationError(w, err)
		return
	}
	sendJSON(w, 200, struct {
		Text string `json:"texto"`
	}{result})
}
