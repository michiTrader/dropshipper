package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// readCurrentVoiceNotes transcribes only the customer's current turn. Older
// notes remain playable and any existing transcription is reused.
func (s *Seller) readCurrentVoiceNotes(ctx context.Context, history []store.Message) (onlyUnreadableVoice bool) {
	first := len(history)
	for first > 0 && history[first-1].Direction == store.DirIn {
		first--
	}
	voiceCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	hasVoice, canAnswer := false, false
	for i := first; i < len(history); i++ {
		m := &history[i]
		if m.Status == store.MsgLate {
			continue
		}
		if m.Kind != "audio" {
			canAnswer = true
			continue
		}
		hasVoice = true
		if m.Transcript == "" && voiceCtx.Err() == nil {
			transcript, err := s.readVoiceFile(voiceCtx, m.MediaPath)
			if err == nil && transcript != "" {
				m.Transcript = transcript
				err = s.Store.SetAudioTranscript(ctx, m.ID, transcript)
			}
			if err != nil {
				s.Store.Audit(ctx, m.Phone, "sistema", "error_audio", "No se pudo procesar la nota de voz")
			}
		}
		canAnswer = canAnswer || m.Transcript != ""
	}
	return hasVoice && !canAnswer
}

func (s *Seller) readVoiceFile(ctx context.Context, name string) (string, error) {
	if s.Voice == nil || s.MediaDir == "" || name == "" || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return "", nil
	}
	extension := strings.ToLower(filepath.Ext(name))
	switch extension {
	case ".ogg", ".mp3", ".wav", ".m4a", ".mp4", ".mpeg", ".mpga", ".webm", ".flac":
	default:
		return "", nil
	}
	root, err := os.OpenRoot(s.MediaDir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	text, err := s.Voice(ctx, extension, file)
	return strings.TrimSpace(text), err
}
