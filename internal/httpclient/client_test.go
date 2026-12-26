package httpclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// newClient returns a client that repeats requests up to 3 times without waiting.
func newClient(hc *http.Client, url string) *Client {
	return New(url, hc, nil, RetryConfig{MaxRetries: 3})
}

func get() Request            { return Request{Method: http.MethodGet, Path: "/"} }
func post() Request           { return Request{Method: http.MethodPost, Path: "/", Body: []byte("body")} }
func repeatablePost() Request { r := post(); r.Repeatable = true; return r }

// dropConnection makes the server close the connection without a response.
func dropConnection(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func answer(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
}

func brokenBody(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Length", "100")
	dropConnection(w, r)
}

func TestDo_SendsRequest(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %s %s", r.Method, r.URL, r.Header.Get("X-Test"), body) //nolint:gosec // not HTML
	}))
	defer server.Close()

	for _, tc := range []struct {
		request Request
		want    string
	}{
		{Request{Method: http.MethodGet, Path: "/a?b=c"}, "GET /v2/a?b=c yes "},
		{Request{Method: http.MethodPost, Path: "/a"}, "POST /v2/a yes "},
		{Request{Method: http.MethodPost, Path: "/a", Body: []byte("body")}, "POST /v2/a yes body"},
		{Request{Method: http.MethodDelete, Path: "/a"}, "DELETE /v2/a yes "},
	} {
		tc.request.Header = http.Header{"X-Test": {"yes"}}
		response, err := newClient(server.Client(), server.URL+"/v2").Do(t.Context(), tc.request)
		if err != nil {
			t.Fatal(err)
		}
		if string(response.Body) != tc.want || response.Status != http.StatusOK {
			t.Errorf("got %d %q, want %q", response.Status, response.Body, tc.want)
		}
	}
}

// TestDo_Repeats counts how often a server gets a request that it answers the
// same way every time.
func TestDo_Repeats(t *testing.T) {
	t.Parallel()
	const once, always = 1, 4
	for _, tc := range []struct {
		name                      string
		handler                   http.HandlerFunc
		get, post, repeatablePost int32
	}{
		{"connection dropped", dropConnection, always, once, always},
		{"body incomplete", brokenBody, always, once, always},
		{"200", answer(200), once, once, once},
		{"400", answer(400), once, once, once},
		{"401", answer(401), once, once, once},
		{"404", answer(404), once, once, once},
		{"408", answer(408), always, once, always},
		{"429", answer(429), always, always, always},
		{"500", answer(500), always, once, always},
		{"502", answer(502), always, once, always},
		{"503", answer(503), always, once, always},
		{"504", answer(504), always, once, always},
	} {
		for _, http2 := range []bool{false, true} {
			for kind, request := range map[string]struct {
				Request
				want int32
			}{
				"GET":             {get(), tc.get},
				"POST":            {post(), tc.post},
				"repeatable POST": {repeatablePost(), tc.repeatablePost},
			} {
				t.Run(fmt.Sprintf("%s, %s, HTTP/2 %t", tc.name, kind, http2), func(t *testing.T) {
					t.Parallel()
					var received atomic.Int32
					handler := func(w http.ResponseWriter, r *http.Request) {
						received.Add(1)
						_, _ = io.Copy(io.Discard, r.Body)
						tc.handler(w, r)
					}
					server := httptest.NewUnstartedServer(http.HandlerFunc(handler))
					server.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
					server.EnableHTTP2 = http2
					server.StartTLS()
					defer server.Close()

					response, err := newClient(server.Client(), server.URL).Do(t.Context(), request.Request)
					if got := received.Load(); got != request.want {
						t.Errorf("the server got the request %d times, want %d", got, request.want)
					}
					if (response == nil) == (err == nil) {
						t.Errorf("got response %v, error %v", response, err)
					}
					noResponse := (*Error)(nil)
					if err != nil && (!errors.As(err, &noResponse) || !noResponse.MaybeReceived) {
						t.Errorf("the error does not say that the server may have the request: %#v", err)
					}
				})
			}
		}
	}
}

// TestDo_HTTP2ProtocolError covers a repetition by net/http itself: it sends a
// request again if a HTTP/2 server refuses it with PROTOCOL_ERROR, even if the
// server got all of it.
func TestDo_HTTP2ProtocolError(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	transport := &http.Transport{
		Protocols: new(http.Protocols),
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go refuseWithProtocolError(server, &received)
			return client, nil
		},
	}
	transport.Protocols.SetUnencryptedHTTP2(true)
	defer transport.CloseIdleConnections()

	// net/http waits longer and longer between its repetitions.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	_, err := newClient(&http.Client{Transport: transport}, "http://ksef.example").Do(ctx, post())
	if err == nil {
		t.Error("no error")
	}
	if got := received.Load(); got != 1 {
		t.Errorf("the server got the request %d times, want 1", got)
	}
}

// refuseWithProtocolError is a HTTP/2 server that reads requests completely and
// then resets their streams.
func refuseWithProtocolError(conn net.Conn, received *atomic.Int32) {
	defer conn.Close()
	const (
		frameData, frameReset, frameSettings, flagEndStream = 0x0, 0x3, 0x4, 0x1
		headerSize                                          = 9
	)
	frame := func(kind byte, stream uint32, payload []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(payload))<<8|uint32(kind)) //nolint:gosec // short
		b = append(b, 0)                                                              // flags
		b = binary.BigEndian.AppendUint32(b, stream)
		return append(b, payload...)
	}
	writes := make(chan []byte, 100)
	defer close(writes)
	go func() {
		for b := range writes {
			_, _ = conn.Write(b)
		}
	}()

	if _, err := io.CopyN(io.Discard, conn, int64(len("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"))); err != nil {
		return
	}
	writes <- frame(frameSettings, 0, nil)
	for {
		header := make([]byte, headerSize)
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}
		size := int64(header[0])<<16 | int64(header[1])<<8 | int64(header[2])
		if _, err := io.CopyN(io.Discard, conn, size); err != nil {
			return
		}
		if header[3] == frameData && header[4]&flagEndStream != 0 {
			received.Add(1)
			writes <- frame(frameReset, binary.BigEndian.Uint32(header[5:]), []byte{0, 0, 0, 1}) // PROTOCOL_ERROR
		}
	}
}

// TestDo_NotReceived covers requests that surely did not reach the server.
func TestDo_NotReceived(t *testing.T) {
	var received, dials atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	for name, brokenConn := range map[string]func() (net.Conn, error){
		"no connection": func() (net.Conn, error) { return nil, errors.New("connection refused") },
		"no TLS": func() (net.Conn, error) {
			client, server := net.Pipe()
			return client, server.Close()
		},
	} {
		for _, broken := range []int32{2, 100} {
			t.Run(fmt.Sprintf("%s for %d attempts", name, broken), func(t *testing.T) {
				received.Store(0)
				dials.Store(0)
				hc := clientWithDialer(t, server, func(ctx context.Context, network, address string) (net.Conn, error) {
					if dials.Add(1) <= broken {
						return brokenConn()
					}
					return new(net.Dialer).DialContext(ctx, network, address)
				})

				response, err := newClient(hc, server.URL).Do(t.Context(), post())
				if broken < 4 {
					if err != nil || response.Status != http.StatusAccepted || received.Load() != 1 {
						t.Errorf("got response %v, error %v, received %d times", response, err, received.Load())
					}
					return
				}
				if noResponse := (*Error)(nil); !errors.As(err, &noResponse) || noResponse.MaybeReceived {
					t.Errorf("the error does not say that the server did not get the request: %#v", err)
				}
				if dials.Load() != 4 || received.Load() != 0 {
					t.Errorf("dialed %d times, received %d times", dials.Load(), received.Load())
				}
			})
		}
	}
}

// clientWithDialer returns a client for the server that connects with dial.
func clientWithDialer(
	t *testing.T, server *httptest.Server, dial func(ctx context.Context, network, address string) (net.Conn, error),
) *http.Client {
	t.Helper()
	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatal("unexpected transport")
	}
	transport = transport.Clone()
	transport.DialContext = dial
	return &http.Client{Transport: transport}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestDo_UnknownTransport uses a transport that does not tell whether it had a
// connection, so the request may have been received.
func TestDo_UnknownTransport(t *testing.T) {
	t.Parallel()
	sent := 0
	hc := &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		sent++
		return nil, errors.New("no idea")
	})}
	_, err := newClient(hc, "http://ksef.example").Do(t.Context(), post())
	if noResponse := (*Error)(nil); !errors.As(err, &noResponse) || !noResponse.MaybeReceived {
		t.Errorf("got %#v", err)
	}
	if sent != 1 {
		t.Errorf("sent %d times, want 1", sent)
	}
}

func TestDo_Redirect(t *testing.T) {
	t.Parallel()
	for _, status := range []int{301, 302, 303, 307, 308} {
		for _, tc := range []struct {
			request Request
			follow  bool
		}{{get(), true}, {post(), false}, {repeatablePost(), false}} {
			t.Run(fmt.Sprintf("%d %s", status, tc.request.Method), func(t *testing.T) {
				t.Parallel()
				var followed atomic.Bool
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/" {
						http.Redirect(w, r, "/other", status)
						return
					}
					followed.Store(true)
				}))
				defer server.Close()

				hc := server.Client()
				response, err := newClient(hc, server.URL).Do(t.Context(), tc.request)
				if err != nil {
					t.Fatal(err)
				}
				if followed.Load() != tc.follow || (response.Status == status) == tc.follow {
					t.Errorf("followed %t, status %d", followed.Load(), response.Status)
				}
				if hc.CheckRedirect != nil {
					t.Error("the client of the caller was changed")
				}
			})
		}
	}
}

func TestDo_ContextEnds(t *testing.T) {
	t.Parallel()

	t.Run("before the request", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := newClient(http.DefaultClient, "http://ksef.example").Do(ctx, post())
		noResponse := (*Error)(nil)
		if !errors.Is(err, context.Canceled) || !errors.As(err, &noResponse) || noResponse.MaybeReceived {
			t.Errorf("got %#v", err)
		}
	})

	t.Run("during the request", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			cancel()
			<-r.Context().Done()
		}))
		defer server.Close()
		_, err := newClient(server.Client(), server.URL).Do(ctx, post())
		noResponse := (*Error)(nil)
		if !errors.Is(err, context.Canceled) || !errors.As(err, &noResponse) || !noResponse.MaybeReceived {
			t.Errorf("got %#v", err)
		}
	})

	t.Run("before the repetition", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(answer(http.StatusTooManyRequests))
		defer server.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		response, err := New(server.URL, server.Client(), nil, RetryConfig{MaxRetries: 1, BaseDelay: time.Minute}).
			Do(ctx, post())
		if response == nil || response.Status != http.StatusTooManyRequests ||
			!errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got response %v, error %v", response, err)
		}
	})
}

func TestDo_WaitsForRetryAfter(t *testing.T) {
	t.Parallel()
	var received atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if received.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer server.Close()

	start := time.Now()
	response, err := newClient(server.Client(), server.URL).Do(t.Context(), post())
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("got response %v, error %v", response, err)
	}
	if elapsed := time.Since(start); elapsed < time.Second {
		t.Errorf("repeated after %s, want at least 1s", elapsed)
	}
	if response.Earlier == nil || response.Earlier.Error() != "HTTP status 429" {
		t.Errorf("Earlier = %v", response.Earlier)
	}
}

func TestRetryConfig_Delay(t *testing.T) {
	t.Parallel()
	limited := func(retryAfter string) *Response {
		return &Response{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {retryAfter}}}
	}
	config := RetryConfig{BaseDelay: time.Second}
	for _, tc := range []struct {
		attempt  int
		response *Response
		want     time.Duration
	}{
		{0, nil, time.Second},
		{1, nil, 2 * time.Second},
		{4, &Response{Status: http.StatusInternalServerError}, 16 * time.Second},
		{5, nil, 30 * time.Second},
		{1000, nil, 30 * time.Second},
		{0, limited("30"), 30 * time.Second},
		{0, limited("3600"), time.Hour},
		{1, limited(""), 2 * time.Second},
		{1, limited("soon"), 2 * time.Second},
		{1, limited("-5"), 2 * time.Second},
	} {
		if got := config.delay(tc.attempt, tc.response); got != tc.want {
			t.Errorf("attempt %d, response %v: %s, want %s", tc.attempt, tc.response, got, tc.want)
		}
	}
}

func TestDo_NegativeRetries_SendsOnce(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(answer(http.StatusAccepted))
	defer server.Close()
	response, err := New(server.URL, server.Client(), nil, RetryConfig{MaxRetries: -1}).Do(t.Context(), post())
	if err != nil || response.Status != http.StatusAccepted {
		t.Errorf("got response %v, error %v", response, err)
	}
}

func TestDo_Logs(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(answer(http.StatusServiceUnavailable))
	defer server.Close()
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	request := post()
	request.Repeatable = true
	request.Header = http.Header{"Authorization": {"Bearer secret"}}
	client := New(server.URL, server.Client(), logger, RetryConfig{MaxRetries: 1})
	if _, err := client.Do(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"method=POST", "path=/", "status=503", "attempt=2"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("%q is missing in the log:\n%s", want, log.String())
		}
	}
	for _, secret := range []string{"secret", "body"} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the log has %q:\n%s", secret, log.String())
		}
	}
}
