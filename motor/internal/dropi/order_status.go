package dropi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// OrderStatus reads the provider's status for exactly the requested order.
func (c *Client) OrderStatus(ctx context.Context, id string) (string, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return "", errors.New("ID de orden de Dropi inválido")
	}
	raw, err := c.do(ctx, http.MethodGet, "/orders/myorders/"+strconv.FormatUint(n, 10), nil)
	if err != nil {
		return "", err
	}
	var reply any
	if err := json.Unmarshal(raw, &reply); err != nil {
		return "", err
	}
	for _, obj := range candidateObjects(reply) {
		if idStr(obj, "id", "order_id") != id {
			continue
		}
		if status, ok := obj["status"].(string); ok && strings.TrimSpace(status) != "" {
			return strings.ToUpper(strings.TrimSpace(status)), nil
		}
	}
	return "", errors.New("Dropi no confirmó el estado de esa orden")
}
