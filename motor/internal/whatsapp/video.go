package whatsapp

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const maxVideoSize = 16_000_000

// mp4Boxes scans immediate children without reading beyond the enclosing box.
func mp4Boxes(data []byte, visit func(string, []byte)) {
	for len(data) >= 8 {
		size := uint64(binary.BigEndian.Uint32(data))
		header := 8
		if size == 1 {
			if len(data) < 16 {
				return
			}
			size, header = binary.BigEndian.Uint64(data[8:]), 16
		} else if size == 0 {
			size = uint64(len(data))
		}
		if size < uint64(header) || size > uint64(len(data)) {
			return
		}
		visit(string(data[4:8]), data[header:int(size)])
		data = data[int(size):]
	}
}

func compatibleMP4(data []byte) bool {
	var codecs []string
	var scan func([]byte, int)
	scan = func(data []byte, depth int) {
		if depth > 5 {
			return
		}
		mp4Boxes(data, func(kind string, body []byte) {
			switch kind {
			case "moov", "trak", "mdia", "minf", "stbl":
				scan(body, depth+1)
			case "stsd":
				if len(body) >= 8 {
					mp4Boxes(body[8:], func(codec string, _ []byte) { codecs = append(codecs, codec) })
				}
			}
		})
	}
	scan(data, 0)
	video, audio := 0, 0
	for _, codec := range codecs {
		switch codec {
		case "avc1", "avc3":
			video++
		case "mp4a":
			audio++
		default:
			return false
		}
	}
	return video == 1 && audio <= 1
}

func findFFmpeg() (string, error) {
	if executable, err := os.Executable(); err == nil {
		name := "ffmpeg"
		if filepath.Ext(executable) == ".exe" {
			name += ".exe"
		}
		for _, dir := range []string{filepath.Dir(executable), filepath.Join(filepath.Dir(executable), "bin")} {
			path := filepath.Join(dir, name)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return exec.LookPath("ffmpeg")
}

func normalizeCloudVideo(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) <= maxVideoSize && compatibleMP4(data) {
		return data, nil
	}
	ffmpeg, err := findFFmpeg()
	if err != nil {
		return nil, errors.New("este video requiere conversión a H.264 y FFmpeg no está disponible")
	}
	dir, err := os.MkdirTemp("", "dropshipper-video-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "original.mp4"), filepath.Join(dir, "whatsapp.mp4")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-i", in, "-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "libx264", "-preset", "fast", "-crf", "24", "-pix_fmt", "yuv420p", "-maxrate", "1600k", "-bufsize", "3200k",
		"-vf", "scale=w='min(1280,iw)':h='min(1280,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2",
		"-c:a", "aac", "-b:a", "96k", "-movflags", "+faststart", out)
	if err := cmd.Run(); err != nil {
		return nil, errors.New("no se pudo convertir el video a H.264 para WhatsApp")
	}
	if stat, err := os.Stat(out); err != nil || stat.Size() > maxVideoSize {
		return nil, errors.New("el video convertido excede el límite de WhatsApp o no se pudo leer")
	}
	return os.ReadFile(out)
}
