package ksef

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/CodartEU/ksef-go/internal/httpclient"
)

// Request is a request to the KSeF API, see [Client.Do].
type Request struct {
	// Method is the HTTP method.
	Method string
	// Path is the path of the operation below [Client.BaseURL], with the query
	// if there is one, for example "/auth/challenge".
	Path string
	// AccessToken is sent as bearer token. Leave it empty for operations that
	// need no login.
	AccessToken string
	// Header has additional headers. The default of Accept and, if there is a
	// Body, of Content-Type is application/json.
	Header http.Header
	// Body is sent as it is.
	Body []byte
	// Repeatable says that it does no harm if KSeF gets the request more than
	// once. GET requests are always repeatable.
	Repeatable bool
}

// Do sends a request to the KSeF API and returns the body of the response. The
// other packages of the SDK use it; call it for operations that they do not
// cover.
//
// A request is repeated, as often as [WithRetryConfig] allows, if it surely did
// not reach KSeF or was refused with HTTP 429. Only GET requests and those with
// Repeatable set are also repeated after other network errors and after HTTP 408
// and 5xx, because KSeF may have processed them.
//
// If the status is not 2xx, the error is a [*RateLimitError], an
// [*AuthenticationError] or a [*KSeFError].
func (c *Client) Do(ctx context.Context, r Request) ([]byte, error) {
	if !strings.HasPrefix(r.Path, "/") {
		return nil, fmt.Errorf("ksef: path %q does not begin with a slash", r.Path)
	}
	header := http.Header{"Accept": {"application/json"}}
	if r.Body != nil {
		header.Set("Content-Type", "application/json")
	}
	for name, values := range r.Header {
		header[http.CanonicalHeaderKey(name)] = values
	}
	if r.AccessToken != "" {
		header.Set("Authorization", "Bearer "+r.AccessToken)
	}

	response, err := c.http.Do(ctx, httpclient.Request{
		Method: r.Method, Path: r.Path, Header: header, Body: r.Body, Repeatable: r.Repeatable,
	})
	if response == nil {
		return nil, fmt.Errorf("ksef: %w", err)
	}
	if response.Status >= http.StatusOK && response.Status < http.StatusMultipleChoices {
		return response.Body, nil
	}
	apiErr := parseError(response)
	if err != nil {
		return nil, fmt.Errorf("%w; %w", apiErr, err)
	}
	if response.Earlier != nil {
		// KSeF may refuse a request only because it has processed it before.
		return nil, fmt.Errorf("%w (repeated after: %v)", apiErr, response.Earlier) //nolint:errorlint // not the cause
	}
	return nil, apiErr
}

// exceptionResponse mirrors the KSeF API's ExceptionResponse JSON shape.
type exceptionResponse struct {
	Exception *exceptionInfo `json:"exception"`
}

type exceptionInfo struct {
	ExceptionDetailList []exceptionDetail `json:"exceptionDetailList"`
	ReferenceNumber     string            `json:"referenceNumber"`
}

type exceptionDetail struct {
	ExceptionCode        int32    `json:"exceptionCode"`
	ExceptionDescription string   `json:"exceptionDescription"`
	Details              []string `json:"details"`
}

// parseError converts a response that is not 2xx into the matching error.
func parseError(response *httpclient.Response) error {
	ksefErr := &KSeFError{HTTPStatus: response.Status}

	var body exceptionResponse
	if json.Unmarshal(response.Body, &body) == nil && body.Exception != nil {
		ksefErr.ReferenceNumber = body.Exception.ReferenceNumber
		for _, d := range body.Exception.ExceptionDetailList {
			ksefErr.Exceptions = append(ksefErr.Exceptions, ExceptionDetail(d))
		}
	}

	switch response.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &AuthenticationError{Cause: ksefErr}
	case http.StatusTooManyRequests:
		return &RateLimitError{RetryAfter: httpclient.RetryAfter(response.Header)}
	default:
		return ksefErr
	}
}
