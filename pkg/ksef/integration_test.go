package ksef_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/auth"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
	"github.com/CodartEU/ksef-go/pkg/ksef/fa3"
	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// The integration tests use the KSeF test environment. They need no account: the
// companies are made up and their certificates self-signed.
//
//	KSEF_INTEGRATION=true go test -run Integration ./pkg/ksef

// TestIntegration_RoundTrip logs in with a certificate and with a KSeF token,
// sends an invoice and downloads it and its UPO.
func TestIntegration_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx, c := newCompany(t)

	c.accessToken = c.logInWithToken(ctx, t)
	s := c.openSession(ctx, t)
	if valid := time.Until(s.ValidUntil); valid < 11*time.Hour || valid > 13*time.Hour {
		t.Errorf("the session is valid for %s, the documentation says 12 hours", valid)
	}

	doc := c.invoice(t, "FV/1")
	sent, err := c.invoices.SubmitInvoice(ctx, s, doc)
	if err != nil {
		t.Fatal(err)
	}
	status := c.waitUntilAccepted(ctx, t, s, sent.ReferenceNumber)
	found, err := c.invoices.FindInvoice(ctx, s, status.InvoiceHash)
	if err != nil || found.KSeFNumber != status.KSeFNumber {
		t.Errorf("FindInvoice: %+v, error %v", found, err)
	}

	stored, err := c.invoices.DownloadInvoice(ctx, s, status.KSeFNumber)
	for ; hasCode(err, notYetAvailable); stored, err = c.invoices.DownloadInvoice(ctx, s, status.KSeFNumber) {
		time.Sleep(time.Second)
	}
	if err != nil || !bytes.Equal(stored, doc) {
		t.Errorf("the downloaded invoice differs, error %v", err)
	}
	for range 2 { // closing a closed session is no error
		closed, closeErr := s.Terminate(ctx)
		if closeErr != nil || closed.Status.Code == session.StatusOpened {
			t.Errorf("Terminate: %+v, error %v", closed, closeErr)
		}
	}
	upo, err := c.invoices.DownloadUPO(ctx, s, sent.ReferenceNumber)
	if err != nil || !bytes.Contains(upo, []byte(status.KSeFNumber)) {
		t.Errorf("the UPO does not have the KSeF number, error %v", err)
	}
}

const notYetAvailable = 21165

func hasCode(err error, code int32) bool {
	var ksefErr *ksef.KSeFError
	return errors.As(err, &ksefErr) && len(ksefErr.Exceptions) > 0 && ksefErr.Exceptions[0].ExceptionCode == code
}

// TestIntegration_LostResponse drops the response of KSeF to an invoice. The
// invoice must be in KSeF once, and the caller must be able to find it.
func TestIntegration_LostResponse(t *testing.T) {
	t.Parallel()
	ctx, c := newCompany(t, ksef.WithHTTPClient(&http.Client{Transport: losesInvoiceResponses{}}))
	s := c.openSession(ctx, t)

	_, err := c.invoices.SubmitInvoice(ctx, s, c.invoice(t, "FV/1"))
	var unknown *invoice.OutcomeUnknownError
	if !errors.As(err, &unknown) {
		t.Fatalf("got error %v", err)
	}
	status, err := s.Terminate(ctx) // now KSeF cannot get the invoice anymore
	if err != nil {
		t.Fatal(err)
	}
	if status.InvoiceCount == nil || *status.InvoiceCount != 1 {
		t.Errorf("the session has %v invoices, want 1", status.InvoiceCount)
	}
	found, err := c.invoices.FindInvoice(ctx, s, unknown.InvoiceHash)
	if err != nil {
		t.Fatal(err)
	}
	c.waitUntilAccepted(ctx, t, s, found.ReferenceNumber)
	if _, err := c.invoices.FindInvoice(ctx, s, "unknown"); !errors.Is(err, invoice.ErrInvoiceNotFound) {
		t.Errorf("FindInvoice of an unknown invoice: %v", err)
	}
}

// losesInvoiceResponses sends invoices to KSeF, but does not return the answer.
type losesInvoiceResponses struct{}

func (losesInvoiceResponses) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && strings.HasSuffix(r.URL.Path, "/invoices") && r.Method == http.MethodPost {
		_ = resp.Body.Close()
		return nil, errors.New("connection lost")
	}
	return resp, err
}

// TestIntegration_EmptySession closes a session without invoices twice.
func TestIntegration_EmptySession(t *testing.T) {
	t.Parallel()
	ctx, c := newCompany(t)
	s := c.openSession(ctx, t)
	for range 2 {
		status, err := s.Terminate(ctx)
		if err != nil || status.Status.Code != session.StatusCancelled {
			t.Fatalf("Terminate: %+v, error %v", status, err)
		}
	}
}

// TestIntegration_QueryAllPages expects every invoice exactly once.
func TestIntegration_QueryAllPages(t *testing.T) {
	t.Parallel()
	ctx, c := newCompany(t)
	s := c.openSession(ctx, t)
	const count, pageSize = 11, 10
	want := map[string]bool{}
	var last *invoice.SubmitResult
	for i := range count {
		number := fmt.Sprintf("FV/%d", i)
		want[number] = true
		var err error
		if last, err = c.invoices.SubmitInvoice(ctx, s, c.invoice(t, number)); err != nil {
			t.Fatal(err)
		}
	}
	c.waitUntilAccepted(ctx, t, s, last.ReferenceNumber)

	// KSeF needs some seconds until a query returns new invoices.
	var got map[string]bool
	for attempt := 0; attempt < 5 && len(got) < count; attempt++ {
		time.Sleep(3 * time.Second)
		got = map[string]bool{}
		filters := invoice.InvoiceQueryFilters{
			SubjectType: invoice.SubjectSeller,
			DateRange:   invoice.QueryDateRange{DateType: invoice.DateTypeInvoicing, From: time.Now().Add(-time.Hour)},
			PageSize:    pageSize,
		}
		for {
			page, err := c.invoices.QueryInvoices(ctx, s, filters)
			if err != nil {
				t.Fatal(err)
			}
			for _, found := range page.Invoices {
				if got[found.InvoiceNumber] || !want[found.InvoiceNumber] {
					t.Errorf("%s was returned twice or is unknown", found.InvoiceNumber)
				}
				got[found.InvoiceNumber] = true
			}
			if !page.HasMore {
				break
			}
			filters.PageOffset = page.NextPageOffset
		}
	}
	if len(got) != count {
		t.Errorf("the query returned %d of %d invoices", len(got), count)
	}
}

// company is a made-up company that is logged in to the KSeF test environment.
type company struct {
	nip         string
	client      *ksef.Client
	accessToken string
	invoices    *invoice.Manager
}

func newCompany(t *testing.T, opts ...ksef.Option) (context.Context, *company) {
	t.Helper()
	if os.Getenv("KSEF_INTEGRATION") != "true" {
		t.Skip("set KSEF_INTEGRATION=true to use the KSeF test environment")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)
	client, err := ksef.NewClient(ksef.Test, opts...)
	if err != nil {
		t.Fatal(err)
	}
	nip := madeUpNIP()
	certPEM, keyPEM, err := ksefcrypto.GenerateTestCertificateEC(nip)
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.NewXAdESAuthenticator(client).Authenticate(ctx, nip, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, &company{nip, client, login.AccessToken, invoice.NewManager(client)}
}

// logInWithToken creates a KSeF token and returns the access token of a login
// with it.
func (c *company) logInWithToken(ctx context.Context, t *testing.T) string {
	t.Helper()
	body, err := c.client.Do(ctx, ksef.Request{
		Method:      http.MethodPost,
		Path:        "/tokens",
		AccessToken: c.accessToken,
		Body:        []byte(`{"permissions": ["InvoiceRead", "InvoiceWrite"], "description": "Test tokena"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var token struct {
		ReferenceNumber string `json:"referenceNumber"`
		Token           string `json:"token"`
		Status          string `json:"status"`
	}
	if err = json.Unmarshal(body, &token); err != nil {
		t.Fatal(err)
	}
	for token.Status != "Active" {
		time.Sleep(500 * time.Millisecond)
		body, err = c.client.Do(ctx, ksef.Request{
			Method: http.MethodGet, Path: "/tokens/" + token.ReferenceNumber, AccessToken: c.accessToken,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(body, &token); err != nil {
			t.Fatal(err)
		}
	}
	key, err := c.client.PublicKey(ctx, ksef.KeyUsageToken)
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.NewTokenAuthenticator(c.client, key).Authenticate(ctx, c.nip, token.Token)
	if err != nil {
		t.Fatal(err)
	}
	return login.AccessToken
}

func (c *company) openSession(ctx context.Context, t *testing.T) *session.OnlineSession {
	t.Helper()
	key, err := c.client.PublicKey(ctx, ksef.KeyUsageSymmetricKey)
	if err != nil {
		t.Fatal(err)
	}
	aesKey, err := ksefcrypto.GenerateAESKey()
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 16)
	_, _ = rand.Read(iv) // never fails
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, key, aesKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.NewManager(c.client).OpenOnline(ctx, c.accessToken, session.FormCodeFA3, session.EncryptionInfo{
		SymmetricKey: aesKey, InitializationVector: iv, EncryptedSymmetricKey: encryptedKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("NIP %s, session %s", c.nip, s.ReferenceNumber)
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if _, err := s.Terminate(closeCtx); err != nil {
			t.Errorf("close session: %v", err)
		}
	})
	return s
}

func (c *company) invoice(t *testing.T, number string) []byte {
	t.Helper()
	address := fa3.Adres{KodKraju: "PL", AdresL1: "ul. Testowa 1, 00-001 Warszawa"}
	doc, err := fa3.NewInvoiceBuilder().
		SetSeller("Firma Testowa Sp. z o.o.", c.nip, address).
		SetBuyer(fa3.Buyer{Name: "Kontrahent Testowy Sp. z o.o.", NIP: "9990000020", Address: address}).
		SetInvoiceNumber(number).
		SetDates(time.Now(), time.Now()).
		AddItem(fa3.LineItem{
			Description: "Usługa doradcza", Unit: "usł.",
			Quantity: "1", UnitNetPrice: "1000.00", NetValue: "1000.00", VATRate: fa3.Stawka23,
		}).
		BuildXML()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func (c *company) waitUntilAccepted(
	ctx context.Context, t *testing.T, s *session.OnlineSession, reference string,
) *invoice.InvoiceStatus {
	t.Helper()
	status, err := c.invoices.PollUntilProcessed(ctx, s, reference, 500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Status.Code.IsAccepted() || status.KSeFNumber == "" {
		t.Fatalf("status %+v", status.Status)
	}
	return status
}

// madeUpNIP returns a random NIP that begins with 999, which makes it unlikely
// that it belongs to somebody.
func madeUpNIP() string {
	for {
		nip := fmt.Sprintf("999%06d", mathrand.IntN(1_000_000)) //nolint:gosec // not a secret
		sum := 0
		for i, weight := range []int{6, 5, 7, 2, 3, 4, 5, 6, 7} {
			sum += int(nip[i]-'0') * weight
		}
		if digit := sum % 11; digit < 10 {
			return fmt.Sprint(nip, digit)
		}
	}
}
