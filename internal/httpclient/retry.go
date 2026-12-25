package httpclient

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// maxDelay limits the back-off, but not a Retry-After of the server.
const maxDelay = 30 * time.Second

// RetryConfig controls how often and when a [Client] repeats requests.
type RetryConfig struct {
	// MaxRetries is the maximum number of additional attempts after the first
	// failure. 0 means no retries.
	MaxRetries int
	// BaseDelay is the initial back-off duration. Each subsequent retry doubles
	// it (exponential back-off).
	BaseDelay time.Duration
}

// delay returns how long to wait after the given attempt, which counts from 0.
func (c RetryConfig) delay(attempt int, response *Response) time.Duration {
	if response != nil && response.Status == http.StatusTooManyRequests {
		if d := RetryAfter(response.Header); d > 0 {
			return d
		}
	}
	d := c.BaseDelay
	for i := 0; i < attempt && d < maxDelay; i++ {
		d *= 2
	}
	return min(d, maxDelay)
}

// mayRepeat reports whether to send the request again after it got this response
// or error.
func mayRepeat(r Request, response *Response, err error) bool {
	if err != nil {
		var noResponse *Error
		return r.Repeatable || (errors.As(err, &noResponse) && !noResponse.MaybeReceived)
	}
	switch status := response.Status; {
	case status == http.StatusTooManyRequests:
		return true // refused before it was processed
	case status == http.StatusRequestTimeout, status >= http.StatusInternalServerError:
		return r.Repeatable
	default:
		return false
	}
}

// RetryAfter returns how long the server asks to wait, or 0 if it does not say.
// KSeF sends a number of seconds.
func RetryAfter(header http.Header) time.Duration {
	seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 32)
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// sleepContext sleeps for d, but returns early if ctx is cancelled.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
