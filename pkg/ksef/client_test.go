package ksef_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodartEU/ksef-go/internal/kseftest"
	"github.com/CodartEU/ksef-go/pkg/ksef"
)

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestNewClient_UnknownEnvironment(t *testing.T) {
	t.Parallel()
	if _, err := ksef.NewClient(ksef.Environment(99)); err == nil {
		t.Error("no error")
	}
}

func TestClient_Do_Headers(t *testing.T) {
	t.Parallel()
	var got http.Header
	client := kseftest.NewClient(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header }))

	for _, tc := range []struct {
		name    string
		request ksef.Request
		want    map[string]string
	}{
		{"defaults", ksef.Request{}, map[string]string{"Accept": "application/json"}},
		{
			"with body and access token",
			ksef.Request{Body: []byte("{}"), AccessToken: "token"},
			map[string]string{
				"Accept": "application/json", "Content-Type": "application/json", "Authorization": "Bearer token",
			},
		},
		{
			"other headers",
			ksef.Request{Body: []byte("<a/>"), Header: http.Header{
				"accept": {"application/xml"}, "Content-Type": {"application/xml"}, "x-continuation-token": {"next"},
			}},
			map[string]string{
				"Accept": "application/xml", "Content-Type": "application/xml", "X-Continuation-Token": "next",
			},
		},
	} {
		tc.request.Method, tc.request.Path = http.MethodPost, "/test"
		if _, err := client.Do(t.Context(), tc.request); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Accept", "Content-Type", "Authorization", "X-Continuation-Token"} {
			if got.Get(name) != tc.want[name] {
				t.Errorf("%s: %s is %q, want %q", tc.name, name, got.Get(name), tc.want[name])
			}
		}
	}
}

func TestClient_Do_RefusesOtherAddresses(t *testing.T) {
	t.Parallel()
	var hosts []string
	client, err := ksef.NewClient(ksef.Test, ksef.WithRetryConfig(0, 0),
		ksef.WithHTTPClient(&http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			return nil, errors.New("not sent")
		})}))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"https://example.com/", "example.com", "@example.com/", ".example.com/", ":80@example.com/", "",
		"//example.com/", "/../../example.com", "/\\example.com",
	} {
		if _, err := client.Do(t.Context(), ksef.Request{Method: http.MethodGet, Path: path}); err == nil {
			t.Errorf("%q: no error", path)
		}
	}
	for _, host := range hosts {
		if host != "api-test.ksef.mf.gov.pl" {
			t.Errorf("a request was sent to %q", host)
		}
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClient_Do_Errors(t *testing.T) {
	t.Parallel()
	const body = `{"exception": {"referenceNumber": "ref-1", "exceptionDetailList": [
		{"exceptionCode": 21405, "exceptionDescription": "Błąd walidacji.", "details": ["szczegół"]}]}}`

	do := func(t *testing.T, status int, body string) error {
		t.Helper()
		_, err := kseftest.NewClient(t, answer(status, body)).Do(t.Context(), ksef.Request{Method: "GET", Path: "/"})
		return err
	}
	for _, status := range []int{307, 400, 404, 500, 503} {
		var ksefErr *ksef.KSeFError
		if err := do(t, status, body); !errors.As(err, &ksefErr) {
			t.Errorf("%d: got %v", status, err)
			continue
		}
		if ksefErr.HTTPStatus != status || ksefErr.ReferenceNumber != "ref-1" || len(ksefErr.Exceptions) != 1 ||
			ksefErr.Exceptions[0].ExceptionCode != 21405 || ksefErr.Exceptions[0].Details[0] != "szczegół" {
			t.Errorf("%d: got %+v", status, ksefErr)
		}
	}
	for _, status := range []int{401, 403} {
		var authErr *ksef.AuthenticationError
		if err := do(t, status, "not JSON"); !errors.As(err, &authErr) || authErr.Cause.HTTPStatus != status {
			t.Errorf("%d: got %v", status, err)
		}
	}
	var rateErr *ksef.RateLimitError
	if err := do(t, http.StatusTooManyRequests, ""); !errors.As(err, &rateErr) {
		t.Errorf("429: got %v", err)
	}
}

func TestClient_Do_RateLimit(t *testing.T) {
	t.Parallel()
	client := kseftest.NewClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}), ksef.WithRetryConfig(1, 0))
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := client.Do(ctx, ksef.Request{Method: http.MethodPost, Path: "/"})
	var rateErr *ksef.RateLimitError
	if !errors.As(err, &rateErr) || rateErr.RetryAfter != 30*time.Second {
		t.Errorf("the error does not say how long to wait: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the error does not say that the context has ended: %v", err)
	}
}

// TestClient_Do_RefusedRepetition covers a request that KSeF processed before the
// connection broke, and therefore refuses when it gets it again.
func TestClient_Do_RefusedRepetition(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	client := kseftest.NewClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if received.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}), ksef.WithRetryConfig(1, 0))

	_, err := client.Do(t.Context(), ksef.Request{Method: http.MethodPost, Path: "/", Repeatable: true})
	var ksefErr *ksef.KSeFError
	if !errors.As(err, &ksefErr) || ksefErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), "502") {
		t.Errorf("the error does not mention the first attempt: %v", err)
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()

	t.Run("retries", func(t *testing.T) {
		t.Parallel()
		var received atomic.Int32
		client := kseftest.NewClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			received.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}), ksef.WithRetryConfig(2, 50*time.Millisecond))
		start := time.Now()
		if _, err := client.Do(t.Context(), ksef.Request{Method: http.MethodGet, Path: "/"}); err == nil {
			t.Error("no error")
		}
		if received.Load() != 3 {
			t.Errorf("sent %d times, want 3", received.Load())
		}
		if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
			t.Errorf("waited %s, want 50 ms and 100 ms", elapsed)
		}
	})

	t.Run("logger", func(t *testing.T) {
		t.Parallel()
		var log bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
		client := kseftest.NewClient(t, answer(http.StatusOK, ""), ksef.WithLogger(logger))
		if _, err := client.Do(t.Context(), ksef.Request{
			Method: http.MethodPost, Path: "/test", AccessToken: "secret", Body: []byte("secret"),
		}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(log.String(), "path=/test") || strings.Contains(log.String(), "secret") {
			t.Errorf("logged: %s", log.String())
		}
	})

	t.Run("no logger", func(t *testing.T) {
		t.Parallel()
		client := kseftest.NewClient(t, answer(http.StatusOK, ""), ksef.WithLogger(nil))
		if _, err := client.Do(t.Context(), ksef.Request{Method: http.MethodGet, Path: "/"}); err != nil {
			t.Error(err)
		}
	})

	t.Run("HTTP client", func(t *testing.T) {
		t.Parallel()
		for env, want := range map[ksef.Environment]string{
			ksef.Test:       "https://api-test.ksef.mf.gov.pl/v2/test",
			ksef.Demo:       "https://api-demo.ksef.mf.gov.pl/v2/test",
			ksef.Production: "https://api.ksef.mf.gov.pl/v2/test",
		} {
			var got string
			hc := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
				got = r.URL.String()
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			})}
			// nil keeps the client that is already set
			client, err := ksef.NewClient(env, ksef.WithHTTPClient(hc), ksef.WithHTTPClient(nil))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Do(t.Context(), ksef.Request{Method: http.MethodGet, Path: "/test"}); err != nil {
				t.Error(err)
			}
			if got != want || client.BaseURL()+"/test" != want || client.Environment() != env {
				t.Errorf("%s: the request went to %q", env, got)
			}
		}
	})
}

type publicKey struct {
	key      crypto.Signer
	usage    []string
	from, to time.Duration // relative to now
}

// certificates returns a response of GET /security/public-key-certificates.
func certificates(t *testing.T, keys []publicKey) string {
	t.Helper()
	type certificate struct {
		Certificate []byte    `json:"certificate"`
		ValidFrom   time.Time `json:"validFrom"`
		ValidTo     time.Time `json:"validTo"`
		Usage       []string  `json:"usage"`
	}
	list := make([]certificate, 0, len(keys))
	for _, k := range keys {
		template := &x509.Certificate{SerialNumber: big.NewInt(1)}
		der, err := x509.CreateCertificate(rand.Reader, template, template, k.key.Public(), k.key)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, certificate{der, time.Now().Add(k.from), time.Now().Add(k.to), k.usage})
	}
	body, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestClient_PublicKey(t *testing.T) {
	t.Parallel()
	var keys [3]*rsa.PrivateKey
	for i := range keys {
		var err error
		if keys[i], err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, symmetric := []string{"KsefTokenEncryption"}, []string{"SymmetricKeyEncryption"}
	both := []string{"KsefTokenEncryption", "SymmetricKeyEncryption"}

	for _, tc := range []struct {
		name                     string
		published                []publicKey
		wantToken, wantSymmetric *rsa.PrivateKey
	}{
		{
			"one key each",
			[]publicKey{
				{key: keys[0], usage: token, from: -9, to: time.Hour},
				{key: keys[1], usage: symmetric, from: -9, to: time.Hour},
			},
			keys[0], keys[1],
		},
		{"one key for both", []publicKey{{key: keys[0], usage: both, from: -9, to: time.Hour}}, keys[0], keys[0]},
		{
			"expired and future keys",
			[]publicKey{
				{key: keys[0], usage: both, from: -2 * time.Hour, to: -time.Hour},
				{key: keys[1], usage: both, from: time.Hour, to: 2 * time.Hour},
				{key: keys[2], usage: both, from: -time.Hour, to: time.Hour},
			},
			keys[2], keys[2],
		},
		{
			"the newest of several valid keys",
			[]publicKey{
				{key: keys[0], usage: both, from: -3 * time.Hour, to: time.Hour},
				{key: keys[1], usage: both, from: -1 * time.Hour, to: time.Hour},
				{key: keys[2], usage: both, from: -2 * time.Hour, to: time.Hour},
			},
			keys[1], keys[1],
		},
		{
			"EC keys, which RSA-OAEP cannot use",
			[]publicKey{
				{key: keys[0], usage: token, from: -2 * time.Hour, to: time.Hour},
				{key: ecKey, usage: both, from: -time.Hour, to: time.Hour},
			},
			keys[0], nil,
		},
		{"no keys", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /security/public-key-certificates",
				answer(http.StatusOK, certificates(t, tc.published)))
			client := kseftest.NewClient(t, mux)
			for usage, want := range map[ksef.KeyUsage]*rsa.PrivateKey{
				ksef.KeyUsageToken: tc.wantToken, ksef.KeyUsageSymmetricKey: tc.wantSymmetric,
			} {
				got, err := client.PublicKey(t.Context(), usage)
				switch {
				case want == nil && err == nil:
					t.Errorf("%s: no error", usage)
				case want != nil && (err != nil || !got.Equal(&want.PublicKey)):
					t.Errorf("%s: wrong key, error %v", usage, err)
				}
			}
		})
	}

	for name, handler := range map[string]http.HandlerFunc{
		"HTTP 500": answer(http.StatusInternalServerError, ""),
		"no JSON":  answer(http.StatusOK, "<html>"),
		"broken certificate": answer(http.StatusOK, `[{"certificate": "AAAA", "usage": ["KsefTokenEncryption"],
			"validFrom": "2000-01-01T00:00:00Z", "validTo": "2100-01-01T00:00:00Z"}]`),
	} {
		if _, err := kseftest.NewClient(t, handler).PublicKey(t.Context(), ksef.KeyUsageToken); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
