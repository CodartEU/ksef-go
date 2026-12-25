package ksef

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/CodartEU/ksef-go/internal/httpclient"
)

// Client sends requests to the KSeF API. Create one with [NewClient] and pass it
// to the constructors of the packages auth, session and invoice.
//
// Client is safe for concurrent use by multiple goroutines.
type Client struct {
	env        Environment
	baseURL    string
	httpClient *http.Client
	logger     *slog.Logger
	retry      httpclient.RetryConfig
	http       *httpclient.Client
}

// Defaults of the options.
const (
	defaultTimeout    = 30 * time.Second
	defaultMaxRetries = 3
	defaultBaseDelay  = 500 * time.Millisecond
)

// NewClient creates a Client targeting the given environment. Zero or more
// [Option] values can be passed to override defaults (HTTP client, logger,
// retry behaviour).
//
// Example:
//
//	client, err := ksef.NewClient(ksef.Test,
//	    ksef.WithLogger(slog.Default()),
//	    ksef.WithRetryConfig(5, time.Second),
//	)
func NewClient(env Environment, opts ...Option) (*Client, error) {
	baseURL, ok := baseURLs[env]
	if !ok {
		return nil, fmt.Errorf("ksef: unknown environment %d", int(env))
	}

	c := &Client{
		env:     env,
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: defaultTimeout,
		},
		logger: slog.Default(),
		retry:  httpclient.RetryConfig{MaxRetries: defaultMaxRetries, BaseDelay: defaultBaseDelay},
	}

	for _, opt := range opts {
		opt(c)
	}
	c.http = httpclient.New(c.baseURL, c.httpClient, c.logger, c.retry)

	return c, nil
}

// Environment returns the environment this client is configured for.
func (c *Client) Environment() Environment { return c.env }

// BaseURL returns the API base URL this client uses for all requests.
func (c *Client) BaseURL() string { return c.baseURL }
