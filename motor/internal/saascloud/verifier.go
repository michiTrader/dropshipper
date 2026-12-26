// Package saascloud verifies WhatsApp Cloud API identities without sending
// messages, subscribing webhooks, or otherwise changing Meta-side state.
package saascloud

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrInvalidInput covers locally invalid identifiers, tokens, and phone
	// number syntax. It intentionally contains none of the supplied values.
	ErrInvalidInput = errors.New("datos de verificación de WhatsApp inválidos")
	// ErrPhoneMismatch means the verified provider record does not match the
	// expected canonical international phone number.
	ErrPhoneMismatch = errors.New("el número de WhatsApp no coincide")
	// ErrVerificationFailed is deliberately generic: provider bodies and
	// transport errors may carry sensitive information.
	ErrVerificationFailed = errors.New("no se pudo verificar WhatsApp con el proveedor")
)

const (
	graphHost       = "graph.facebook.com"
	responseMaxSize = 32 * 1024
	tokenMaxSize    = 4096
)

var (
	versionPattern = regexp.MustCompile(`^v[1-9][0-9]{0,2}\.(?:0|[1-9][0-9]?)$`)
	idPattern      = regexp.MustCompile(`^[1-9][0-9]{0,31}$`)
	phonePattern   = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	// RFC 6750 b64token alphabet, including optional trailing padding. Do not
	// accept arbitrary whitespace or control characters in Authorization.
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
)

// Verifier checks the provider's phone number record against an expected
// canonical international number. A passing check is not a webhook,
// registration, or messaging test.
type Verifier interface {
	Verify(ctx context.Context, phoneNumberID, accessToken, expectedPhone string) error
}

type verifier struct {
	version string
	client  *http.Client
}

// NewVerifier builds a read-only Graph API identity verifier. A version must
// be explicitly configured so an expired API version cannot be hidden by a
// hardcoded fallback.
func NewVerifier(graphVersion string) (Verifier, error) {
	return newVerifier(graphVersion, &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          10,
	})
}

// newVerifier permits a mock RoundTripper in package tests without exposing a
// caller-controlled host or weakening TLS in production.
func newVerifier(version string, transport http.RoundTripper) (Verifier, error) {
	if !versionPattern.MatchString(version) || transport == nil {
		return nil, ErrInvalidInput
	}
	return &verifier{
		version: version,
		client: &http.Client{
			Transport: transport,
			Timeout:   12 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				// Any redirect is rejected as a failed verification. In
				// particular never forward the bearer to another origin.
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (v *verifier) Verify(ctx context.Context, phoneNumberID, accessToken, expectedPhone string) error {
	if ctx == nil || !idPattern.MatchString(phoneNumberID) ||
		len(accessToken) > tokenMaxSize || !tokenPattern.MatchString(accessToken) ||
		!phonePattern.MatchString(expectedPhone) {
		return ErrInvalidInput
	}
	endpoint := url.URL{
		Scheme:   "https",
		Host:     graphHost,
		Path:     "/" + v.version + "/" + phoneNumberID,
		RawQuery: url.Values{"fields": {"id,display_phone_number"}}.Encode(),
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return ErrVerificationFailed
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := v.client.Do(req)
	if err != nil {
		return ErrVerificationFailed
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > responseMaxSize {
		return ErrVerificationFailed
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseMaxSize+1))
	if err != nil || len(raw) > responseMaxSize {
		return ErrVerificationFailed
	}
	// Decode one complete object, rejecting duplicate identity fields. The
	// provider may add unrelated fields; never expose provider response data.
	id, display, ok := decodeIdentity(raw)
	if !ok || id != phoneNumberID {
		return ErrVerificationFailed
	}
	actual, ok := canonicalDisplay(display)
	if !ok {
		return ErrVerificationFailed
	}
	if actual != expectedPhone {
		return ErrPhoneMismatch
	}
	return nil
}

func decodeIdentity(raw []byte) (id, display string, ok bool) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	start, err := dec.Token()
	if err != nil || start != json.Delim('{') {
		return "", "", false
	}
	seen := make(map[string]bool)
	for dec.More() {
		tok, err := dec.Token()
		key, isString := tok.(string)
		if err != nil || !isString || seen[key] {
			return "", "", false
		}
		seen[key] = true
		switch key {
		case "id":
			err = dec.Decode(&id)
		case "display_phone_number":
			err = dec.Decode(&display)
		default:
			var ignored json.RawMessage
			err = dec.Decode(&ignored)
		}
		if err != nil {
			return "", "", false
		}
	}
	end, err := dec.Token()
	if err != nil || end != json.Delim('}') {
		return "", "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", "", false
	}
	return id, display, seen["id"] && seen["display_phone_number"] && idPattern.MatchString(id)
}

// canonicalDisplay permits the provider's display formatting without
// guessing a country prefix, accepting extensions, or treating a domestic
// number as international. Parenthesis groups must be balanced/non-empty.
func canonicalDisplay(display string) (string, bool) {
	if len(display) > 64 {
		return "", false
	}
	s := strings.Trim(display, " ")
	if len(s) < 2 || s[0] != '+' {
		return "", false
	}
	last := s[len(s)-1]
	if (last < '0' || last > '9') && last != ')' {
		return "", false
	}
	var out strings.Builder
	out.WriteByte('+')
	inGroup, groupDigits := false, 0
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			out.WriteByte(c)
			if inGroup {
				groupDigits++
			}
		case c == ' ':
		case c == '-':
			// A separator must be between number groups, never leading,
			// doubled, or the last character of a group.
			before := strings.TrimRight(s[:i], " ")
			after := strings.TrimLeft(s[i+1:], " ")
			if len(before) < 2 || len(after) == 0 {
				return "", false
			}
			a, b := before[len(before)-1], after[0]
			if ((a < '0' || a > '9') && a != ')') ||
				((b < '0' || b > '9') && b != '(') {
				return "", false
			}
		case c == '(' && !inGroup:
			inGroup, groupDigits = true, 0
		case c == ')' && inGroup && groupDigits != 0:
			inGroup = false
		default:
			return "", false
		}
	}
	canonical := out.String()
	return canonical, !inGroup && phonePattern.MatchString(canonical)
}
