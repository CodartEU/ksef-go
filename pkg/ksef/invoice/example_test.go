package invoice_test

import (
	"context"
	"errors"

	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// If the connection breaks while an invoice is sent, find out whether KSeF has it
// before you send it again.
func ExampleManager_FindInvoice() { //nolint:testableexamples // needs KSeF
	// submit returns the reference number of the invoice, or an empty string if
	// KSeF does not have it, so that it can be sent again in a new session.
	submit := func(
		ctx context.Context, invoices *invoice.Manager, sess *session.OnlineSession, invoiceXML []byte,
	) (string, error) {
		result, err := invoices.SubmitInvoice(ctx, sess, invoiceXML)
		if err == nil {
			return result.ReferenceNumber, nil
		}
		var unknown *invoice.OutcomeUnknownError
		if !errors.As(err, &unknown) {
			return "", err // KSeF does not have the invoice
		}

		// After this, KSeF does not take the invoice anymore if it is still on its way.
		if _, err = sess.Terminate(ctx); err != nil {
			return "", err // still unknown
		}
		status, err := invoices.FindInvoice(ctx, sess, unknown.InvoiceHash)
		if errors.Is(err, invoice.ErrInvoiceNotFound) {
			return "", nil
		}
		if err != nil {
			return "", err // still unknown
		}
		return status.ReferenceNumber, nil
	}
	_ = submit
}
