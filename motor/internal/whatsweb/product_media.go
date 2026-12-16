package whatsweb

import (
	"context"
	"errors"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func (m *Manager) SendProductMedia(ctx context.Context, to, mime string, data []byte) (string, error) {
	if m == nil {
		return "", ErrNotConnected
	}
	jid, err := ParseTo(to)
	if err != nil {
		return "", err
	}
	cli, err := m.waitConnected(ctx)
	if err != nil {
		return "", err
	}
	mediaType := whatsmeow.MediaImage
	switch mime {
	case "image/jpeg", "image/png":
	case "video/mp4":
		mediaType = whatsmeow.MediaVideo
	default:
		return "", errors.New("formato multimedia no admitido")
	}
	u, err := cli.Upload(ctx, data, mediaType)
	if err != nil {
		return "", err
	}
	msg := &waE2E.Message{}
	if mediaType == whatsmeow.MediaVideo {
		msg.VideoMessage = &waE2E.VideoMessage{URL: proto.String(u.URL), DirectPath: proto.String(u.DirectPath), Mimetype: proto.String(mime), MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: proto.Uint64(u.FileLength)}
	} else {
		msg.ImageMessage = &waE2E.ImageMessage{URL: proto.String(u.URL), DirectPath: proto.String(u.DirectPath), Mimetype: proto.String(mime), MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: proto.Uint64(u.FileLength)}
	}
	resp, err := cli.SendMessage(ctx, jid, msg)
	return resp.ID, err
}
