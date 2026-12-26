package saascloud

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func mockResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		Request:       r,
		StatusCode:    status,
		Header:        make(http.Header),
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

const (
	testToken = "fixture-secret_123"
	testID    = "1234567890"
	testPhone = "+12025550101"
	testJSON  = `{"id":"1234567890","display_phone_number":"+1 (202) 555-0101"}`
)

func TestVerifyReadOnlyCanonicalIdentity(t *testing.T) {
	calls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.Body != nil ||
			r.URL.Scheme != "https" || r.URL.Host != graphHost ||
			r.URL.Path != "/v21.0/"+testID ||
			r.URL.Query().Get("fields") != "id,display_phone_number" ||
			len(r.URL.Query()) != 1 || strings.Contains(r.URL.String(), testToken) {
			t.Fatalf("unexpected verify request: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Fatal("token not passed solely in Authorization")
		}
		return mockResponse(r, 200, testJSON), nil
	})
	v, err := newVerifier("v21.0", transport)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(context.Background(), testID, testToken, testPhone); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected one provider GET, got %d", calls)
	}
}

func TestVerifierRejectsInvalidInputBeforeIO(t *testing.T) {
	calls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return mockResponse(r, 200, testJSON), nil
	})
	for _, version := range []string{"", "21.0", "v0.0", "v21.00", "v21", "v21.0/else", "v21.0?x", "https://external.test/v21.0", " v21.0", "v21.0\n"} {
		if _, err := newVerifier(version, transport); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid version %q not rejected: %v", version, err)
		}
	}
	if _, err := NewVerifier(""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("explicit graph version required: %v", err)
	}
	v, err := newVerifier("v21.0", transport)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "0", "01", "123/...", "123?token=x", "123#hash", "%31", "12 3", "１２３", strings.Repeat("1", 33)} {
		if err := v.Verify(context.Background(), id, testToken, testPhone); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid ID %q not rejected: %v", id, err)
		}
	}
	for _, token := range []string{"", "foo bar", "foo\r\nHeader: injected", "foo\tbar", "foo=bar", "\u0000", "foo|bar", strings.Repeat("x", tokenMaxSize+1)} {
		if err := v.Verify(context.Background(), testID, token, testPhone); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid token not rejected: %v", err)
		}
	}
	for _, phone := range []string{"", "12025550101", "+1 2025550101", "+02025550101", "+123", "+1234567890123456", "+12025550101 ext 7", "+１２０２５５５０１０１"} {
		if err := v.Verify(context.Background(), testID, testToken, phone); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("noncanonical expected phone %q not rejected: %v", phone, err)
		}
	}
	if err := v.Verify(nil, testID, testToken, testPhone); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("nil context not rejected: %v", err)
	}
	if calls != 0 {
		t.Fatalf("invalid inputs made provider calls: %d", calls)
	}
}

func TestVerifyChecksIdentityAndBoundedResponse(t *testing.T) {
	tests := []struct {
		name string
		code int
		body string
		want error
	}{
		{"different-provider-id", 200, `{"id":"42","display_phone_number":"+12025550101"}`, ErrVerificationFailed},
		{"wrong-phone", 200, `{"id":"1234567890","display_phone_number":"+1 (202) 555-0102"}`, ErrPhoneMismatch},
		{"no-plus", 200, `{"id":"1234567890","display_phone_number":"1 (202) 555-0101"}`, ErrVerificationFailed},
		{"unbalanced", 200, `{"id":"1234567890","display_phone_number":"+1 (202 555-0101"}`, ErrVerificationFailed},
		{"double-hyphen", 200, `{"id":"1234567890","display_phone_number":"+1--2025550101"}`, ErrVerificationFailed},
		{"leading-hyphen", 200, `{"id":"1234567890","display_phone_number":"+-12025550101"}`, ErrVerificationFailed},
		{"extension", 200, `{"id":"1234567890","display_phone_number":"+12025550101 ext 3"}`, ErrVerificationFailed},
		{"incomplete", 200, `{"id":"1234567890","display_phone_number":"+1202"}`, ErrVerificationFailed},
		{"missing-id", 200, `{"display_phone_number":"+12025550101"}`, ErrVerificationFailed},
		{"missing-phone", 200, `{"id":"1234567890"}`, ErrVerificationFailed},
		{"numeric-id", 200, `{"id":1234567890,"display_phone_number":"+12025550101"}`, ErrVerificationFailed},
		{"duplicate-id", 200, `{"id":"42","id":"1234567890","display_phone_number":"+12025550101"}`, ErrVerificationFailed},
		{"duplicate-phone", 200, `{"id":"1234567890","display_phone_number":"+12025550102","display_phone_number":"+12025550101"}`, ErrVerificationFailed},
		{"non-json", 200, "<html>provider response</html>", ErrVerificationFailed},
		{"trailing-json", 200, testJSON + " {}", ErrVerificationFailed},
		{"trailing-garbage", 200, testJSON + "garbage", ErrVerificationFailed},
		{"oversized", 200, testJSON + strings.Repeat(" ", responseMaxSize), ErrVerificationFailed},
		{"unauthorized", 401, fmt.Sprintf(`{"error":{"message":"%s"}}`, testToken), ErrVerificationFailed},
		{"provider-error", 429, `{"error":{"message":"rate limit"}}`, ErrVerificationFailed},
		{"wrong-success-status", 201, testJSON, ErrVerificationFailed},
		{"extra-field", 200, `{"id":"1234567890","display_phone_number":"+12025550101","quality_rating":"GREEN"}`, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, err := newVerifier("v21.0", roundTripFunc(func(r *http.Request) (*http.Response, error) {
				// Model a chunked response with no known content length to
				// exercise the bounded reader, not only Content-Length.
				resp := mockResponse(r, tc.code, tc.body)
				resp.ContentLength = -1
				return resp, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			err = v.Verify(context.Background(), testID, testToken, testPhone)
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Fatal("provider data leaked in error")
			}
		})
	}
}

func TestNoRedirectAndTransportErrorRedacted(t *testing.T) {
	calls := 0
	v, err := newVerifier("v21.0", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		resp := mockResponse(r, http.StatusTemporaryRedirect, "")
		resp.Header.Set("Location", "https://external.test/collect?data="+testToken)
		return resp, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(context.Background(), testID, testToken, testPhone); !errors.Is(err, ErrVerificationFailed) ||
		strings.Contains(err.Error(), testToken) || calls != 1 {
		t.Fatalf("redirect followed or error leaked: calls=%d, err=%v", calls, err)
	}
	v, err = newVerifier("v21.0", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial failed for bearer %s", testToken)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(context.Background(), testID, testToken, testPhone); !errors.Is(err, ErrVerificationFailed) ||
		strings.Contains(err.Error(), testToken) {
		t.Fatalf("transport error not redacted: %v", err)
	}
}
