package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"

	"github.com/michiTrader/dropshipper/motor/internal/rules"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const (
	zonasKey         = "zonas"
	zonasAnteriorKey = "zonas_anterior"
)

// getZones returns the rules in force, ready for the editor in Ajustes.
func (s *Server) getZones(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"config": s.Zones.Doc()}
	if _, err := s.Store.GetSetting(r.Context(), zonasAnteriorKey); err == nil {
		out["puede_deshacer"] = true
	}
	writeJSON(w, 200, out)
}

// putZones validates and applies the rules edited in the panel. They take
// effect immediately for the seller, the zone query and new orders; the
// previous rules are kept so the change can be undone.
func (s *Server) putZones(w http.ResponseWriter, r *http.Request) {
	var doc rules.ZoneDoc
	if err := readJSON(r, &doc); err != nil {
		writeErr(w, errors.New("las reglas de zona enviadas no son válidas"))
		return
	}
	s.zonesMu.Lock()
	defer s.zonesMu.Unlock()
	before := s.Zones.Doc()
	if err := s.Zones.Replace(doc); err != nil {
		writeErr(w, err)
		return
	}
	after := s.Zones.Doc()
	if !reflect.DeepEqual(before, after) {
		s.rememberZones(r.Context(), before, after)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "config": after})
}

// undoZones restores the rules that were in force before the last change. The
// replaced rules are kept, so pressing again toggles back.
func (s *Server) undoZones(w http.ResponseWriter, r *http.Request) {
	s.zonesMu.Lock()
	defer s.zonesMu.Unlock()
	raw, err := s.Store.GetSetting(r.Context(), zonasAnteriorKey)
	if err != nil {
		writeErr(w, errors.New("No hay ningún cambio reciente de zonas para deshacer"))
		return
	}
	var prev rules.ZoneDoc
	if err := json.Unmarshal([]byte(raw), &prev); err != nil {
		writeErr(w, errors.New("las reglas de zona anteriores no se pueden leer"))
		return
	}
	replaced := s.Zones.Doc()
	if err := s.Zones.Replace(prev); err != nil {
		writeErr(w, err)
		return
	}
	after := s.Zones.Doc()
	if !reflect.DeepEqual(replaced, after) {
		s.rememberZones(r.Context(), replaced, after)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "config": after})
}

// rememberZones stores the replacement for an undo and records the change in
// the audit trail.
func (s *Server) rememberZones(ctx context.Context, previous, next rules.ZoneDoc) {
	if raw, err := json.Marshal(previous); err == nil {
		_ = s.Store.SetSettingQuiet(ctx, zonasAnteriorKey, string(raw))
	}
	if raw, err := json.Marshal(next); err == nil {
		_ = s.Store.SetSettingQuiet(ctx, zonasKey, string(raw))
	}
	s.Store.Audit(ctx, "", "dueno", "zonas_editadas", zonesSummary(previous)+" → "+zonesSummary(next))
}

// zonesSummary describes the rules in one audit-friendly line.
func zonesSummary(d rules.ZoneDoc) string {
	excepciones := 0
	for _, dept := range d.Departamentos {
		excepciones += len(dept.Ciudades)
	}
	return fmt.Sprintf("por defecto %s; %d departamentos; %d excepciones; %d barrios; normal paga %s",
		d.PorDefecto, len(d.Departamentos), excepciones, len(d.Barrios), d.Politicas[rules.RiskNormal].Pago)
}

// RestoreZones applies the rules saved from the panel, if any. Without saved
// rules the ones loaded from zonas.yaml stay in force.
func (s *Server) RestoreZones(ctx context.Context) error {
	if s.Store == nil || s.Zones == nil {
		return nil
	}
	raw, err := s.Store.GetSetting(ctx, zonasKey)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc rules.ZoneDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return err
	}
	return s.Zones.Replace(doc)
}
