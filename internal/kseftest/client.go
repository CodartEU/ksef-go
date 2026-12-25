// Package kseftest helps to test the SDK without KSeF.
package kseftest

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/CodartEU/ksef-go/pkg/ksef"
)

// NewClient returns a client whose requests go to a local server with the given
// handler, which gets the paths without the prefix /v2. The client does not
// repeat requests unless opts say so.
func NewClient(t *testing.T, handler http.Handler, opts ...ksef.Option) *ksef.Client {
	t.Helper()
	server := httptest.NewServer(http.StripPrefix("/v2", handler))
	t.Cleanup(server.Close)
	return ClientFor(t, server, opts...)
}

// ClientFor is like [NewClient] for a server that is already running and gets
// the paths with the prefix /v2.
func ClientFor(t *testing.T, server *httptest.Server, opts ...ksef.Option) *ksef.Client {
	t.Helper()
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Transport: redirect{to: address, transport: server.Client().Transport}}
	client, err := ksef.NewClient(ksef.Test,
		append([]ksef.Option{ksef.WithHTTPClient(hc), ksef.WithRetryConfig(0, 0)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// redirect sends all requests to one server.
type redirect struct {
	to        *url.URL
	transport http.RoundTripper
}

// RoundTrip implements [http.RoundTripper].
func (r redirect) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.URL.Scheme, request.URL.Host = r.to.Scheme, r.to.Host
	return r.transport.RoundTrip(request) //nolint:wrapcheck // as transparent as possible
}
