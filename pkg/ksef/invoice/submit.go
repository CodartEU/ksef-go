package invoice

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// Manager sends, looks up, queries and downloads invoices. It is safe for
// concurrent use by multiple goroutines.
type Manager struct {
	client *ksef.Client
}

// NewManager creates a Manager.
func NewManager(client *ksef.Client) *Manager {
	return &Manager{client: client}
}

// SubmitInvoice encrypts invoiceXML using the session's AES key and submits
// it to KSeF for processing within the given online session.
//
// The session must be open (StatusOpened) and must have been created with
// [session.EncryptionInfo.SymmetricKey] set so that the AES key is available
// for encryption.
//
// Returns a [SubmitResult] whose ReferenceNumber can be passed to
// [Manager.GetInvoiceStatus] or [Manager.PollUntilProcessed] to track
// processing.
//
// The invoice is only sent again if KSeF surely did not take it: if there was no
// connection, or after HTTP 429. If it is unknown whether KSeF took it, the error
// is an [*OutcomeUnknownError]. All other errors mean that KSeF does not have the
// invoice.
func (m *Manager) SubmitInvoice(ctx context.Context, s *session.OnlineSession, invoiceXML []byte) (*SubmitResult, error) {
	if len(s.AESKey) == 0 {
		return nil, fmt.Errorf("invoice: submit: session AES key is missing; set EncryptionInfo.SymmetricKey when opening the session")
	}
	if len(s.IV) == 0 {
		return nil, fmt.Errorf("invoice: submit: session IV is missing; set EncryptionInfo.InitializationVector when opening the session")
	}

	// SHA-256 of the original plaintext invoice.
	origDigest := sha256.Sum256(invoiceXML)
	invoiceHashB64 := base64.StdEncoding.EncodeToString(origDigest[:])

	// Encrypt using the session's IV (the same IV sent to KSeF at session open).
	// KSeF uses that IV to decrypt; the output is ciphertext only — no prepended IV.
	encBytes, err := ksefcrypto.EncryptAESCBCWithIV(invoiceXML, s.AESKey, s.IV)
	if err != nil {
		return nil, fmt.Errorf("invoice: submit: encrypt: %w", err)
	}

	// SHA-256 of the ciphertext.
	encDigest := sha256.Sum256(encBytes)
	encHashB64 := base64.StdEncoding.EncodeToString(encDigest[:])

	body, err := json.Marshal(sendInvoiceRequest{
		InvoiceHash:             invoiceHashB64,
		InvoiceSize:             int64(len(invoiceXML)),
		EncryptedInvoiceHash:    encHashB64,
		EncryptedInvoiceSize:    int64(len(encBytes)),
		EncryptedInvoiceContent: base64.StdEncoding.EncodeToString(encBytes),
	})
	if err != nil {
		return nil, fmt.Errorf("invoice: submit: encode request: %w", err)
	}

	// Not repeatable: KSeF would take the invoice twice and refuse the second one,
	// whose reference number the caller would get.
	raw, err := m.client.Do(ctx, ksef.Request{
		Method:      http.MethodPost,
		Path:        "/sessions/online/" + s.ReferenceNumber + "/invoices",
		AccessToken: s.AccessToken(),
		Body:        body,
	})
	var resp sendInvoiceResponse
	if err == nil {
		if err = json.Unmarshal(raw, &resp); err == nil && resp.ReferenceNumber == "" {
			err = errors.New("the response has no reference number")
		}
	}
	if err != nil {
		if maybeTaken(err) {
			err = &OutcomeUnknownError{InvoiceHash: invoiceHashB64, Cause: err}
		}
		return nil, fmt.Errorf("invoice: submit: %w", err)
	}

	return &SubmitResult{ReferenceNumber: resp.ReferenceNumber}, nil
}

// ── wire types ─────────────────────────────────────────────────────────────────

type sendInvoiceRequest struct {
	InvoiceHash             string `json:"invoiceHash"`
	InvoiceSize             int64  `json:"invoiceSize"`
	EncryptedInvoiceHash    string `json:"encryptedInvoiceHash"`
	EncryptedInvoiceSize    int64  `json:"encryptedInvoiceSize"`
	EncryptedInvoiceContent string `json:"encryptedInvoiceContent"`
	// OfflineMode declares offline-mode invoicing. Omitted when false (default).
	OfflineMode bool `json:"offlineMode,omitempty"`
}

type sendInvoiceResponse struct {
	ReferenceNumber string `json:"referenceNumber"`
}
