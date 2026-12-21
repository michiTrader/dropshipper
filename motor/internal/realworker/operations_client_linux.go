//go:build linux

package realworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"syscall"
	"time"
)

func ReadCatalog(ctx context.Context, id, key string, offset int) (CatalogSnapshot, error) {
	if !ValidOffset(offset) {
		return CatalogSnapshot{}, errors.New("invalid offset")
	}
	return workerOperation(ctx, id, key, http.MethodGet, CatalogEndpoint, url.Values{"offset": {strconv.Itoa(offset)}}, nil, func(v CatalogSnapshot) string { return v.Worker })
}
func ReadContacts(ctx context.Context, id, key string, offset int, archived bool) (ContactsSnapshot, error) {
	if !ValidOffset(offset) {
		return ContactsSnapshot{}, errors.New("invalid offset")
	}
	return workerOperation(ctx, id, key, http.MethodGet, ContactsEndpoint, url.Values{"offset": {strconv.Itoa(offset)}, "archived": {strconv.FormatBool(archived)}}, nil, func(v ContactsSnapshot) string { return v.Worker })
}
func ReadConversation(ctx context.Context, id, key, phone string, before int64) (ConversationSnapshot, error) {
	if !ValidPhone(phone) || before < 0 {
		return ConversationSnapshot{}, errors.New("invalid conversation")
	}
	v, err := workerOperation(ctx, id, key, http.MethodGet, ConversationEndpoint, url.Values{"phone": {phone}, "before": {strconv.FormatInt(before, 10)}}, nil, func(v ConversationSnapshot) string { return v.Worker })
	if err == nil && v.Contact.Phone != phone {
		return ConversationSnapshot{}, errors.New("wrong contact response")
	}
	return v, err
}
func SetProductActive(ctx context.Context, id, key, sku string, active bool) (ProductActiveSnapshot, error) {
	if !ValidSKU(sku) {
		return ProductActiveSnapshot{}, errors.New("invalid product")
	}
	b, err := json.Marshal(activeRequest{SKU: sku, Active: &active})
	if err != nil {
		return ProductActiveSnapshot{}, err
	}
	v, err := workerOperation(ctx, id, key, http.MethodPost, ProductActiveEndpoint, nil, b, func(v ProductActiveSnapshot) string { return v.Worker })
	if err == nil && (v.SKU != sku || v.Active != active) {
		return ProductActiveSnapshot{}, errors.New("wrong product response")
	}
	return v, err
}
func workerOperation[T any](ctx context.Context, id, key, method, endpoint string, q url.Values, body []byte, identity func(T) string) (T, error) {
	var zero T
	if !ValidID(id) || ValidateKey(key) != nil {
		return zero, errors.New("invalid worker configuration")
	}
	path := SocketPath(id)
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0660 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return zero, errors.New("worker socket unavailable")
	}
	dial := net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial.DialContext(ctx, "unix", path) }}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("worker redirect rejected") }}
	return requestOperation(ctx, client, id, key, method, endpoint, q, body, identity)
}
func requestOperation[T any](ctx context.Context, client *http.Client, id, key, method, endpoint string, q url.Values, body []byte, identity func(T) string) (T, error) {
	var zero T
	u := url.URL{Scheme: "http", Host: Host, Path: endpoint, RawQuery: q.Encode()}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set(WorkerIdentityHeader, id)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return zero, errors.New("worker unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return zero, ErrWorkerNotFound
	}
	if res.StatusCode != 200 {
		return zero, errors.New("worker request failed")
	}
	lim := &io.LimitedReader{R: res.Body, N: maxResponseBytes + 1}
	d := json.NewDecoder(lim)
	d.DisallowUnknownFields()
	var v T
	if d.Decode(&v) != nil || identity(v) != id || d.Decode(new(any)) != io.EOF || lim.N <= 0 {
		return zero, errors.New("worker response rejected")
	}
	return v, nil
}
