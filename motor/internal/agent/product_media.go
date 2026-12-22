package agent

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var videoRequest = regexp.MustCompile(`^(?:(?:hola|buenas|oye|oe) )?(?:videos?|(?:(?:me |nos )?(?:puedes |puede |podrias |podria )?(?:tienes|tienen|hay|quiero(?: ver)?|puedo ver|muestra(?:me)?|ver|veria|mandame|manda[s]?|enviame|envia[s]?|comparte[s]?|pasa(?:me|s)?|mostrar|mandar|enviar|compartir|pasar)) (?:un |el |algun )?videos?(?: (?:de|del|para|mostrando|donde|como|por) .+)?)(?: por favor| porfa)?$`)

func (s *Seller) directVideo(ctx context.Context, turn string, productSKU string) (Reply, bool) {
	if !videoRequest.MatchString(turn) {
		return Reply{}, false
	}
	p, err := s.productFor(productSKU)
	if err != nil {
		return Reply{Bubbles: []string{askProduct}}, true
	}
	items, err := s.Store.ProductMediaList(ctx, p.SKU)
	if err != nil {
		return Reply{}, false
	}
	var video *ProductAttachment
	for _, item := range items {
		if item.MIME != "video/mp4" || !item.Active {
			continue
		}
		if video != nil {
			// A more specific request may need the model to choose among videos.
			return Reply{}, false
		}
		video = &ProductAttachment{SKU: p.SKU, ID: item.ID}
	}
	if video == nil {
		return Reply{Bubbles: []string{"Por ahora no tengo un video de ese producto disponible para enviarte."}}, true
	}
	return Reply{Media: video}, true
}

type ProductAttachment struct {
	SKU string
	ID  int64
}

func (s *Seller) productMaterial(ctx context.Context, tool, args string, out *Reply) (string, error) {
	var in struct {
		SKU string `json:"producto_sku"`
		ID  int64  `json:"material_id"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return "", err
	}
	p, ok := s.Catalog.Get(in.SKU)
	if !ok || !p.Active {
		return "", errors.New("elige el producto activo solicitado por el cliente")
	}
	if tool == "listar_material_producto" {
		rows, err := s.Store.ProductMediaList(ctx, p.SKU)
		if err != nil {
			return "", err
		}
		published := []store.ProductMedia{}
		for _, m := range rows {
			if m.Active {
				published = append(published, m)
			}
		}
		return toJSON(map[string]any{"producto": p.Name, "materiales": published,
			"instruccion": "Si la lista está vacía, no le digas al cliente que no tienes foto o video: responde con la información del producto y sigue la conversación. Nunca menciones archivos, adjuntos ni el sistema."}), nil
	}
	if out.Media != nil {
		return "", errors.New("ya hay un archivo preparado en esta respuesta")
	}
	m, data, err := s.Store.ReadProductMedia(ctx, p.SKU, in.ID)
	if err != nil || !m.Active {
		return "", errors.New("ese archivo no está habilitado para el producto")
	}
	if m.Description == "" && s.DescribePhoto != nil && m.MIME != "video/mp4" {
		if description, err := s.DescribePhoto(ctx, m.MIME, data); err == nil && description != "" {
			m.Description = truncate(description, 500)
			_ = s.Store.DescribeProductPhoto(ctx, p.SKU, m.ID, m.Description)
		}
	}
	out.Media = &ProductAttachment{SKU: p.SKU, ID: m.ID}
	return toJSON(map[string]any{"preparado": true, "tipo": m.MIME, "descripcion": m.Description, "instruccion": "No menciones el archivo, ni digas que lo envías o que ya salió: el sistema lo adjunta por separado. Responde solo con la información del producto. Si falta una descripción, no inventes qué aparece."}), nil
}
