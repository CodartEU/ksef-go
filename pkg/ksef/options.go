package ksef

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/CodartEU/ksef-go/internal/httpclient"
)

// Option is a functional option that configures a [Client].
type Option func(*Client)

// WithHTTPClient replaces the default HTTP client, which has a timeout of 30
// seconds, for all API calls. If hc is nil, the default is kept.
//
// Its transport must not repeat requests on its own, because that could send an
// invoice twice. Redirects are only followed for GET requests.
//
// The addresses of the KSeF environments are fixed. To use a test server, pass
// a client whose transport sends the requests there, as in the example.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithLogger sets the logger for the method, path, status and duration of each
// request, at debug level. Credentials and invoices are not logged. The default
// is [slog.Default]; pass nil to disable logging entirely.
func WithLogger(l *slog.Logger) Option {
	return func(c *Client) {
		c.logger = l
	}
}

// WithRetryConfig controls how often the client repeats a request that is safe
// to repeat, see [Client.Do]. maxRetries is the maximum number of additional
// attempts after the first failure (0 means no retries). baseDelay is the
// initial back-off duration; each subsequent retry doubles it, up to 30 seconds.
// After HTTP 429 the client waits as long as KSeF asks for instead.
//
// The default is 3 retries and 500 ms.
func WithRetryConfig(maxRetries int, baseDelay time.Duration) Option {
	return func(c *Client) {
		c.retry = httpclient.RetryConfig{MaxRetries: maxRetries, BaseDelay: baseDelay}
	}
}
