package invoice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/CodartEU/ksef-go/internal/httpclient"
	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// ErrInvoiceNotFound is returned by [Manager.FindInvoice] if the session does not
// have the invoice.
var ErrInvoiceNotFound = errors.New("invoice: the session does not have this invoice")

// OutcomeUnknownError is returned by [Manager.SubmitInvoice] if the invoice was
// sent, but it is unknown whether KSeF has taken it: the connection broke, or the
// answer was neither a reference number nor a refusal.
//
// Do not send the invoice again before you have looked it up with
// [Manager.FindInvoice].
type OutcomeUnknownError struct {
	// InvoiceHash is the SHA-256 of the invoice XML in Base64. KSeF returns it as
	// [InvoiceStatus.InvoiceHash] and [InvoiceMetadata.InvoiceHashBase64].
	InvoiceHash string
	// Cause is what went wrong.
	Cause error
}

// Error implements the error interface.
func (e *OutcomeUnknownError) Error() string {
	return fmt.Sprintf("KSeF may have taken the invoice with the hash %s: %v", e.InvoiceHash, e.Cause)
}

// Unwrap returns the cause.
func (e *OutcomeUnknownError) Unwrap() error { return e.Cause }

// maybeTaken reports whether KSeF may have taken an invoice although
// [ksef.Client.Do] returned err.
func maybeTaken(err error) bool {
	var noResponse *httpclient.Error
	if errors.As(err, &noResponse) {
		return noResponse.MaybeReceived
	}
	var rateLimit *ksef.RateLimitError
	if errors.As(err, &rateLimit) {
		return false
	}
	var refused *ksef.KSeFError
	return !errors.As(err, &refused) ||
		refused.HTTPStatus < http.StatusBadRequest ||
		refused.HTTPStatus == http.StatusRequestTimeout ||
		refused.HTTPStatus >= http.StatusInternalServerError
}

// FindInvoice looks for an invoice in the session, which may be closed already,
// and returns [ErrInvoiceNotFound] if it is not there. invoiceHash is the SHA-256
// of the invoice XML in Base64, for example from an [OutcomeUnknownError]. If the
// session has the invoice more than once, the result is the one that is not
// refused as a duplicate.
//
// Right after an [OutcomeUnknownError] the invoice may still be on its way.
// Close the session first to be sure: KSeF takes no invoices for a closed
// session, so an invoice that is not found then was not taken.
func (m *Manager) FindInvoice(
	ctx context.Context, s *session.OnlineSession, invoiceHash string,
) (*InvoiceStatus, error) {
	var duplicate *InvoiceStatus
	for continuation := ""; ; {
		request := ksef.Request{
			Method:      http.MethodGet,
			Path:        "/sessions/" + s.ReferenceNumber + "/invoices?pageSize=1000",
			AccessToken: s.AccessToken(),
		}
		if continuation != "" {
			request.Header = http.Header{"X-Continuation-Token": {continuation}}
		}
		raw, err := m.client.Do(ctx, request)
		if err != nil {
			return nil, fmt.Errorf("invoice: find: %w", err)
		}
		var page sessionInvoicesResponse
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("invoice: find: decode response: %w", err)
		}
		for _, found := range page.Invoices {
			if found.InvoiceHash != invoiceHash {
				continue
			}
			status := found.toInvoiceStatus()
			if status.Status.Code != StatusDuplicate {
				return status, nil
			}
			duplicate = status
		}
		if continuation = page.ContinuationToken; continuation == "" {
			break
		}
	}
	if duplicate == nil {
		return nil, ErrInvoiceNotFound
	}
	return duplicate, nil
}

// sessionInvoicesResponse mirrors the GET /sessions/{referenceNumber}/invoices
// response body.
type sessionInvoicesResponse struct {
	ContinuationToken string                         `json:"continuationToken"`
	Invoices          []sessionInvoiceStatusResponse `json:"invoices"`
}
