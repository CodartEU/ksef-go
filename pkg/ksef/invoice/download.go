package invoice

import (
	"context"
	"fmt"
	"net/http"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// DownloadInvoice fetches the XML document of the invoice identified by
// ksefNumber from the KSeF repository. Of the session s it only uses the access
// token.
//
// The returned bytes are the raw XML content of the invoice.
func (m *Manager) DownloadInvoice(ctx context.Context, s *session.OnlineSession, ksefNumber string) ([]byte, error) {
	data, err := m.download(ctx, s, "/invoices/ksef/"+ksefNumber)
	if err != nil {
		return nil, fmt.Errorf("invoice: download: %w", err)
	}
	return data, nil
}

// DownloadUPO fetches the UPO (Urzędowe Potwierdzenie Odbioru) XML for the
// invoice identified by invoiceRef within the session identified by s.
//
// The UPO is available as soon as the invoice has reached [StatusAccepted].
// invoiceRef is the ReferenceNumber returned by [Manager.SubmitInvoice].
//
// The session may be already terminated. The access token of s is still used, so
// it must not have expired.
func (m *Manager) DownloadUPO(ctx context.Context, s *session.OnlineSession, invoiceRef string) ([]byte, error) {
	data, err := m.download(ctx, s, "/sessions/"+s.ReferenceNumber+"/invoices/"+invoiceRef+"/upo")
	if err != nil {
		return nil, fmt.Errorf("invoice: download upo: %w", err)
	}
	return data, nil
}

// download fetches an XML document.
func (m *Manager) download(ctx context.Context, s *session.OnlineSession, path string) ([]byte, error) {
	return m.client.Do(ctx, ksef.Request{ //nolint:wrapcheck // the callers say what failed
		Method:      http.MethodGet,
		Path:        path,
		AccessToken: s.AccessToken(),
		Header:      http.Header{"Accept": {"application/xml"}},
	})
}
