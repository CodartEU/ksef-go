// Package httpclient sends HTTP requests, logs them and repeats those that are
// safe to repeat. It knows nothing about KSeF.
package httpclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// Client sends requests to one server. It is safe for concurrent use.
type Client struct {
	baseURL string
	// get follows redirects like the client of the caller, other never does.
	get, other *http.Client
	logger     *slog.Logger
	retry      RetryConfig
}

// New creates a Client. The paths of all requests are appended to baseURL. If
// logger is nil, nothing is logged. hc is not changed.
func New(baseURL string, hc *http.Client, logger *slog.Logger, retry RetryConfig) *Client {
	other := *hc
	other.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{baseURL: baseURL, get: hc, other: &other, logger: logger, retry: retry}
}

// Request is a request to the server of a [Client].
type Request struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
	// Repeatable says that it does no harm if the server gets the request more
	// than once. GET requests are always repeatable.
	Repeatable bool
}

// Response is an answer of the server, with any status.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	// Earlier is what went wrong before the request was repeated, or nil.
	Earlier error
}

// Error says that a request got no response.
type Error struct {
	// MaybeReceived is false if the server surely did not get the request.
	MaybeReceived bool
	Err           error
}

// Error implements the error interface.
func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// Do sends the request and repeats it if that is safe and may help. The error
// contains an [*Error] if there is no response. If ctx ends before the request
// can be repeated, Do returns an error and also the last response, if any.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	r.Repeatable = r.Repeatable || r.Method == http.MethodGet
	request, err := http.NewRequestWithContext(ctx, r.Method, c.baseURL+r.Path, http.NoBody)
	if err != nil {
		return nil, &Error{Err: err}
	}
	for name, values := range r.Header {
		request.Header[name] = values
	}

	var earlier error
	for attempt := 0; ; attempt++ {
		response, err := c.send(request, r, attempt)
		if response != nil {
			response.Earlier = earlier
		}
		if attempt >= c.retry.MaxRetries || ctx.Err() != nil || !mayRepeat(r, response, err) {
			return response, err
		}
		if waitErr := sleepContext(ctx, c.retry.delay(attempt, response)); waitErr != nil {
			if err != nil {
				return nil, fmt.Errorf("%w; not repeated: %w", err, waitErr)
			}
			return response, fmt.Errorf("not repeated: %w", waitErr)
		}
		earlier = err
		if response != nil {
			earlier = fmt.Errorf("HTTP status %d", response.Status)
		}
	}
}

// send sends the request once.
func (c *Client) send(request *http.Request, r Request, attempt int) (*Response, error) {
	ctx := request.Context()
	if err := ctx.Err(); err != nil {
		return nil, &Error{Err: err}
	}

	// The request surely did not reach the server if the transport looked for a
	// connection and never got one. A transport that does not report this may
	// have sent it.
	var wantsConn, hasConn atomic.Bool
	request = request.Clone(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GetConn: func(string) { wantsConn.Store(true) },
		GotConn: func(httptrace.GotConnInfo) { hasConn.Store(true) },
	}))
	if r.Body != nil {
		request.Body = io.NopCloser(bytes.NewReader(r.Body))
		request.ContentLength = int64(len(r.Body))
		// Without GetBody, net/http cannot send the body again on its own. It does
		// that for example if a HTTP/2 server resets the stream with PROTOCOL_ERROR,
		// even if the server has received everything.
		if r.Repeatable {
			request.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(r.Body)), nil }
		}
	}

	hc := c.other
	if r.Method == http.MethodGet {
		hc = c.get
	}
	start := time.Now()
	resp, err := hc.Do(request) //nolint:gosec // baseURL has the host, the caller only the path
	if err != nil {
		c.log(ctx, r, 0, time.Since(start), attempt)
		return nil, &Error{MaybeReceived: hasConn.Load() || !wantsConn.Load(), Err: err}
	}
	defer resp.Body.Close() //nolint:errcheck // nothing to do about it
	body, err := io.ReadAll(resp.Body)
	c.log(ctx, r, resp.StatusCode, time.Since(start), attempt)
	if err != nil && isSuccess(resp.StatusCode) {
		return nil, &Error{MaybeReceived: true, Err: fmt.Errorf("read response of %s %s: %w", r.Method, r.Path, err)}
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

func isSuccess(status int) bool {
	return status >= http.StatusOK && status < http.StatusMultipleChoices
}

// log emits a debug-level log line, if a logger is configured. Status 0 means
// that there was no response.
func (c *Client) log(ctx context.Context, r Request, status int, elapsed time.Duration, attempt int) {
	if c.logger == nil {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.String("path", r.Path),
		slog.Duration("duration", elapsed),
	}
	if status != 0 {
		attrs = append(attrs, slog.Int("status", status))
	}
	if attempt > 0 {
		attrs = append(attrs, slog.Int("attempt", attempt+1))
	}
	c.logger.LogAttrs(ctx, slog.LevelDebug, "ksef: request", attrs...)
}
