package ksef

import (
	"fmt"
	"time"
)

// ExceptionDetail represents a single error entry returned by the KSeF API
// inside an ExceptionResponse body.
type ExceptionDetail struct {
	// ExceptionCode is the numeric KSeF error code (e.g. 21405).
	ExceptionCode int32
	// ExceptionDescription is the human-readable description of the error,
	// typically in Polish.
	ExceptionDescription string
	// Details contains optional additional context provided by the API.
	Details []string
}

// KSeFError is returned when the KSeF API responds with a non-2xx status. It
// preserves the full list of exception details so callers can inspect individual
// error codes.
type KSeFError struct {
	// HTTPStatus is the HTTP response status code (e.g. 400, 404).
	HTTPStatus int
	// ReferenceNumber is the KSeF correlation identifier from the response,
	// if present.
	ReferenceNumber string
	// Exceptions contains the individual error entries reported by the API. It
	// is empty if the response does not describe the error.
	Exceptions []ExceptionDetail
}

// Error implements the error interface. It formats the first exception, if any.
func (e *KSeFError) Error() string {
	if len(e.Exceptions) == 0 {
		return fmt.Sprintf("ksef: API error (HTTP %d)", e.HTTPStatus)
	}
	first := e.Exceptions[0]
	return fmt.Sprintf("ksef: API error (HTTP %d, code %d): %s",
		e.HTTPStatus, first.ExceptionCode, first.ExceptionDescription)
}

// AuthenticationError is returned when the KSeF API rejects a request due to
// invalid or expired credentials (HTTP 401 / 403).
type AuthenticationError struct {
	// Cause has the details of the response.
	Cause *KSeFError
}

// Error implements the error interface.
func (e *AuthenticationError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("ksef: authentication failed: %s", e.Cause.Error())
	}
	return "ksef: authentication failed"
}

// Unwrap returns the underlying error so errors.As can traverse the chain.
func (e *AuthenticationError) Unwrap() error { return e.Cause }

// RateLimitError is returned when the KSeF API responds with HTTP 429
// (Too Many Requests). The caller should wait at least RetryAfter before
// retrying.
type RateLimitError struct {
	// RetryAfter is the duration the caller should wait before retrying.
	// It is taken from the Retry-After response header, and 0 without it.
	RetryAfter time.Duration
}

// Error implements the error interface.
func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("ksef: rate limit exceeded, retry after %s", e.RetryAfter)
	}
	return "ksef: rate limit exceeded"
}
