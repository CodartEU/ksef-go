package invoice_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CodartEU/ksef-go/internal/kseftest"
	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

var testInvoice = []byte("<Faktura/>")

// testInvoiceHash is what KSeF calls invoiceHash.
func testInvoiceHash() string {
	sum := sha256.Sum256(testInvoice)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// openSession returns the invoice manager and an open session of a server that
// handles invoices with the given handlers.
func openSession(
	t *testing.T, routes map[string]http.HandlerFunc, opts ...ksef.Option,
) (*invoice.Manager, *session.OnlineSession) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /sessions/online", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"referenceNumber": %q}`, testSessionRef)
	})
	mux.HandleFunc("GET /sessions/"+testSessionRef, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status": {"code": 100}}`)
	})
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, handler)
	}
	client := kseftest.NewClient(t, mux, opts...)
	key, iv := make([]byte, 32), make([]byte, 16)
	_, _ = rand.Read(key)
	s, err := session.NewManager(client).OpenOnline(t.Context(), "token", session.FormCodeFA3,
		session.EncryptionInfo{SymmetricKey: key, InitializationVector: iv, EncryptedSymmetricKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return invoice.NewManager(client), s
}

const sendRoute = "POST /sessions/online/" + testSessionRef + "/invoices"

// TestSubmitInvoice_SendsOnce is about servers that may have taken the invoice.
// They must not get it again, and the caller must learn that it may be there.
func TestSubmitInvoice_SendsOnce(t *testing.T) {
	t.Parallel()
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	accepted := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, body)
		}
	}
	for name, respond := range map[string]http.HandlerFunc{
		"connection dropped": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"response cut off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"referenceNumber":`)
			panic(http.ErrAbortHandler)
		},
		"408":                   status(http.StatusRequestTimeout),
		"500":                   status(http.StatusInternalServerError),
		"502":                   status(http.StatusBadGateway),
		"503":                   status(http.StatusServiceUnavailable),
		"504":                   status(http.StatusGatewayTimeout),
		"202 without body":      accepted(""),
		"202 without reference": accepted("{}"),
		"202 with HTML":         accepted("<html></html>"),
		"307": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "invoices") // relative: the same URL again
			w.WriteHeader(http.StatusTemporaryRedirect)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var received atomic.Int32
			invoices, s := openSession(t, map[string]http.HandlerFunc{
				sendRoute: func(w http.ResponseWriter, r *http.Request) {
					received.Add(1)
					_, _ = io.Copy(io.Discard, r.Body)
					respond(w, r)
				},
			}, ksef.WithRetryConfig(3, 0))

			_, err := invoices.SubmitInvoice(t.Context(), s, testInvoice)
			if got := received.Load(); got != 1 {
				t.Errorf("KSeF got the invoice %d times, want 1", got)
			}
			var unknown *invoice.OutcomeUnknownError
			if !errors.As(err, &unknown) {
				t.Fatalf("got error %v, want an OutcomeUnknownError", err)
			}
			if unknown.InvoiceHash != testInvoiceHash() || unknown.Cause == nil {
				t.Errorf("got %+v", unknown)
			}
		})
	}
}

func TestSubmitInvoice_Timeout(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	invoices, s := openSession(t, map[string]http.HandlerFunc{
		sendRoute: func(_ http.ResponseWriter, r *http.Request) {
			received.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		},
	}, ksef.WithRetryConfig(3, 0))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := invoices.SubmitInvoice(ctx, s, testInvoice)
	var unknown *invoice.OutcomeUnknownError
	if !errors.As(err, &unknown) || !errors.Is(err, context.DeadlineExceeded) || received.Load() != 1 {
		t.Errorf("got error %v, sent %d times", err, received.Load())
	}
}

// TestSubmitInvoice_Refused is about answers that prove that KSeF did not take
// the invoice.
func TestSubmitInvoice_Refused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ status, wantSent int }{
		{http.StatusBadRequest, 1},
		{http.StatusUnauthorized, 1},
		{http.StatusForbidden, 1},
		{http.StatusRequestEntityTooLarge, 1},
		{http.StatusTooManyRequests, 4},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()
			var received atomic.Int32
			invoices, s := openSession(t, map[string]http.HandlerFunc{
				sendRoute: func(w http.ResponseWriter, _ *http.Request) {
					received.Add(1)
					w.WriteHeader(tc.status)
				},
			}, ksef.WithRetryConfig(3, 0))

			_, err := invoices.SubmitInvoice(t.Context(), s, testInvoice)
			if unknown := (*invoice.OutcomeUnknownError)(nil); err == nil || errors.As(err, &unknown) {
				t.Errorf("got error %v, want one that is not an OutcomeUnknownError", err)
			}
			if got := int(received.Load()); got != tc.wantSent {
				t.Errorf("sent %d times, want %d", got, tc.wantSent)
			}
		})
	}
}

func TestSubmitInvoice_AfterRateLimit(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	invoices, s := openSession(t, map[string]http.HandlerFunc{
		sendRoute: func(w http.ResponseWriter, _ *http.Request) {
			if received.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			fmt.Fprintf(w, `{"referenceNumber": %q}`, testInvoiceRef)
		},
	}, ksef.WithRetryConfig(1, 0))
	result, err := invoices.SubmitInvoice(t.Context(), s, testInvoice)
	if err != nil || result.ReferenceNumber != testInvoiceRef {
		t.Errorf("got %+v, error %v", result, err)
	}
}

// TestSubmitInvoice_NotReached is about a server that cannot be reached, so the
// invoice may be sent again.
func TestSubmitInvoice_NotReached(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		brokenDials int32
		wantErr     bool
	}{{"at first", 2, false}, {"at all", 100, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var received, dials atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				received.Add(1)
				fmt.Fprintf(w, `{"referenceNumber": %q}`, testInvoiceRef)
			}))
			defer server.Close()
			transport, ok := server.Client().Transport.(*http.Transport)
			if !ok {
				t.Fatal("unexpected transport")
			}
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if dials.Add(1) <= tc.brokenDials {
					return nil, errors.New("connection refused")
				}
				return new(net.Dialer).DialContext(ctx, network, address)
			}
			client := kseftest.ClientFor(t, server, ksef.WithRetryConfig(3, 0))
			_, s := openSession(t, nil)

			_, err := invoice.NewManager(client).SubmitInvoice(t.Context(), s, testInvoice)
			if unknown := (*invoice.OutcomeUnknownError)(nil); (err != nil) != tc.wantErr || errors.As(err, &unknown) {
				t.Errorf("got error %v", err)
			}
			if want := int32(1); !tc.wantErr && received.Load() != want {
				t.Errorf("KSeF got the invoice %d times, want %d", received.Load(), want)
			}
		})
	}
}

func TestSubmitInvoice_Concurrently(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	invoices, s := openSession(t, map[string]http.HandlerFunc{
		sendRoute: func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"referenceNumber": "%d"}`, received.Add(1))
		},
		"GET /sessions/" + testSessionRef + "/invoices/{ref}": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"status": {"code": 200}}`)
		},
	})
	const count = 20
	var wg sync.WaitGroup
	for range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := invoices.SubmitInvoice(t.Context(), s, testInvoice)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := invoices.PollUntilProcessed(t.Context(), s, result.ReferenceNumber, 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if received.Load() != count {
		t.Errorf("sent %d times, want %d", received.Load(), count)
	}
}

func TestFindInvoice(t *testing.T) {
	t.Parallel()
	entry := func(reference, hash string, status int) string {
		return fmt.Sprintf(`{"referenceNumber": %q, "invoiceHash": %q, "status": {"code": %d}}`,
			reference, hash, status)
	}
	hash := testInvoiceHash()
	for _, tc := range []struct {
		name  string
		pages []string // of the listing
		want  string   // reference number, or empty if it is not found
	}{
		{"empty session", []string{""}, ""},
		{"other invoices only", []string{entry("a", "other", 200), entry("b", "different", 200)}, ""},
		{"first page", []string{entry("a", "other", 200) + "," + entry("b", hash, 150)}, "b"},
		{"last page", []string{entry("a", "other", 200), entry("b", "other", 200), entry("c", hash, 200)}, "c"},
		{"sent again", []string{entry("a", hash, 440), entry("b", hash, 200)}, "b"},
		{"duplicate of another session", []string{entry("a", hash, 440)}, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			invoices, s := openSession(t, map[string]http.HandlerFunc{
				"GET /sessions/" + testSessionRef + "/invoices": func(w http.ResponseWriter, r *http.Request) {
					page, next := 0, ""
					_, _ = fmt.Sscan(r.Header.Get("X-Continuation-Token"), &page)
					if page+1 < len(tc.pages) {
						next = strconv.Itoa(page + 1)
					}
					if got := r.URL.Query().Get("pageSize"); got != "1000" {
						t.Errorf("pageSize = %q", got)
					}
					fmt.Fprintf(w, `{"invoices": [%s], "continuationToken": %q}`, tc.pages[page], next)
				},
			})
			got, err := invoices.FindInvoice(t.Context(), s, hash)
			if tc.want == "" {
				if !errors.Is(err, invoice.ErrInvoiceNotFound) {
					t.Errorf("got %+v, error %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ReferenceNumber != tc.want || got.InvoiceHash != hash {
				t.Errorf("got %+v, want reference number %s", got, tc.want)
			}
		})
	}

	t.Run("KSeF refuses", func(t *testing.T) {
		t.Parallel()
		invoices, s := openSession(t, nil)
		_, err := invoices.FindInvoice(t.Context(), s, hash)
		if err == nil || errors.Is(err, invoice.ErrInvoiceNotFound) {
			t.Errorf("got error %v, which must not say that the invoice is not there", err)
		}
	})
}

// TestQueryInvoices_IsRepeated: a query changes nothing in KSeF.
func TestQueryInvoices_IsRepeated(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	invoices, s := openSession(t, map[string]http.HandlerFunc{
		"POST /invoices/query/metadata": func(w http.ResponseWriter, _ *http.Request) {
			if received.Add(1) == 1 {
				panic(http.ErrAbortHandler)
			}
			_, _ = io.WriteString(w, `{"invoices": []}`)
		},
	}, ksef.WithRetryConfig(1, 0))
	if _, err := invoices.QueryInvoices(t.Context(), s, baseFilters()); err != nil {
		t.Error(err)
	}
}
