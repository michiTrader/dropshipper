package api

import "net/http"

func (s *Server) orderVolume(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	if _, err := s.Store.GetOrder(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	price, err := s.Store.VolumeFloor(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]int64{"minimo_unitario": price})
}

func (s *Server) setOrderVolume(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in struct {
		Price int64 `json:"minimo_unitario"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Sales.SetVolumeFloor(r.Context(), id, in.Price); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]int64{"minimo_unitario": in.Price})
}
