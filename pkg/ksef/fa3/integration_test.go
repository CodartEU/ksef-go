package fa3

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	mathrand "math/rand/v2"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/CodartEU/ksef-go/internal/httpclient"
	"github.com/CodartEU/ksef-go/pkg/ksef/auth"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

const ksefTestHost = "api-test.ksef.mf.gov.pl"

// TestIntegration_KSeFAcceptsInvoices sends every invoice of supportedInvoices
// to the KSeF test environment. Corrections refer to an invoice that was sent
// just before. Self-billed invoices are sent by the buyer. The NIPs are made up
// and the certificates self-signed, so it needs no account:
//
//	KSEF_INTEGRATION=true go test -run Integration ./pkg/ksef/fa3
func TestIntegration_KSeFAcceptsInvoices(t *testing.T) {
	t.Parallel()
	if os.Getenv("KSEF_INTEGRATION") != "true" {
		t.Skip("set KSEF_INTEGRATION=true to send invoices to the KSeF test environment")
	}
	groups := map[string][]invoiceCase{
		"taxed":       taxedInvoices(),
		"untaxed":     untaxedInvoices(),
		"other":       otherInvoices(),
		"annotated":   annotatedInvoices(),
		"corrections": supportedCorrections(),
	}
	for name, cases := range groups {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each group has its own seller and session
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			openTestSession(ctx, t).sendCases(ctx, t, cases)
		})
	}

	t.Run("self-billed", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		sellerNIP, k := madeUpNIP(), openTestSession(ctx, t)
		grantSelfBilling(ctx, t, sellerNIP, k.nip)
		buyer := testBuyer()
		buyer.NIP = k.nip
		for i, tc := range selfBilledInvoices() {
			b := newTestInvoice(sellerNIP, fmt.Sprintf("FV/%d", i), time.Now()).SetBuyer(buyer)
			k.waitUntilAccepted(ctx, t, k.send(ctx, t, tc.name, tc.buildOriginal(b)))
		}
	})

	t.Run("original outside KSeF", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		original := testCorrection()
		original.KSeFNumber, original.OutsideKSeF = "", true
		k := openTestSession(ctx, t)
		k.waitUntilAccepted(ctx, t, k.send(ctx, t, "original outside KSeF",
			newTestInvoice(k.nip, "KOR/1", time.Now()).
				CorrectInvoice(original).CorrectItem(item("2.00", "23"), item("1.00", "23"))))
	})
}

// sendCases sends the invoices and then their corrections.
func (k *ksefSession) sendCases(ctx context.Context, t *testing.T, cases []invoiceCase) {
	t.Helper()
	today := time.Now()
	number := func(prefix string, i int) string { return fmt.Sprintf("%s/%d", prefix, i) }

	originals := make([]sentInvoice, len(cases))
	for i, tc := range cases {
		b := tc.buildOriginal(newTestInvoice(k.nip, number("FV", i), today))
		originals[i] = k.send(ctx, t, tc.name, b)
	}
	var corrections []sentInvoice
	types := []string{KorektaDataPierwotna, KorektaDataKorekty, KorektaDataInna}
	for i, tc := range cases {
		ksefNumber := k.waitUntilAccepted(ctx, t, originals[i])
		if tc.correct == nil {
			continue
		}
		b := tc.build(newTestInvoice(k.nip, number("KOR", i), today), CorrectedInvoice{
			Number: number("FV", i), IssueDate: today, KSeFNumber: ksefNumber,
			Reason: "Test korekty", Type: types[i%len(types)],
		})
		corrections = append(corrections, k.send(ctx, t, tc.name+", KOR", b))
	}
	for _, s := range corrections {
		k.waitUntilAccepted(ctx, t, s)
	}
}

// ksefSession is an open session of a made-up company.
type ksefSession struct {
	nip      string
	session  *session.OnlineSession
	invoices *invoice.Manager
}

type sentInvoice struct {
	name, reference string
}

func newTestClient() *httpclient.Client {
	return httpclient.New("https://"+ksefTestHost+"/v2",
		&http.Client{Timeout: time.Minute, Transport: testEnvironmentOnly{}}, nil, httpclient.DefaultRetryConfig)
}

// logIn returns an access token of a company with a self-signed certificate.
func logIn(ctx context.Context, t *testing.T, hc *httpclient.Client, nip string) string {
	t.Helper()
	certPEM, keyPEM, err := ksefcrypto.GenerateTestCertificateEC(nip)
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.NewXAdESAuthenticator(hc).Authenticate(ctx, nip, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return login.AccessToken
}

func openTestSession(ctx context.Context, t *testing.T) *ksefSession {
	t.Helper()
	hc, nip := newTestClient(), madeUpNIP()
	accessToken := logIn(ctx, t, hc, nip)

	aesKey, err := ksefcrypto.GenerateAESKey()
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, 16)
	_, _ = rand.Read(iv) // never fails
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, symmetricKeyEncryptionKey(ctx, t, hc), aesKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.NewManager(hc).OpenOnline(ctx, accessToken, session.FormCodeFA3, session.EncryptionInfo{
		SymmetricKey: aesKey, InitializationVector: iv, EncryptedSymmetricKey: encryptedKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("NIP %s, session %s", nip, s.ReferenceNumber)
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if _, err := s.Terminate(closeCtx); err != nil {
			t.Errorf("close session: %v", err)
		}
	})
	return &ksefSession{nip: nip, session: s, invoices: invoice.NewManager(hc)}
}

func (k *ksefSession) send(ctx context.Context, t *testing.T, name string, b *InvoiceBuilder) sentInvoice {
	t.Helper()
	doc, err := b.BuildXML()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	result, err := k.invoices.SubmitInvoice(ctx, k.session, doc)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return sentInvoice{name, result.ReferenceNumber}
}

// waitUntilAccepted returns the KSeF number.
func (k *ksefSession) waitUntilAccepted(ctx context.Context, t *testing.T, s sentInvoice) string {
	t.Helper()
	status, err := k.invoices.PollUntilProcessed(ctx, k.session, s.reference, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("%s: %v", s.name, err)
	}
	if !status.Status.Code.IsAccepted() || status.KSeFNumber == "" {
		t.Errorf("%s: status %d %s %q", s.name, status.Status.Code, status.Status.Description, status.Status.Details)
	}
	t.Logf("%-55s %d %s", s.name, status.Status.Code, status.KSeFNumber)
	return status.KSeFNumber
}

// grantSelfBilling lets the buyer issue invoices in the name of the seller and
// waits until KSeF has processed that.
func grantSelfBilling(ctx context.Context, t *testing.T, sellerNIP, buyerNIP string) {
	t.Helper()
	hc := newTestClient()
	headers := map[string]string{"Authorization": "Bearer " + logIn(ctx, t, hc, sellerNIP)}
	grant := struct {
		SubjectIdentifier map[string]string `json:"subjectIdentifier"`
		Permission        string            `json:"permission"`
		Description       string            `json:"description"`
		SubjectDetails    map[string]string `json:"subjectDetails"`
	}{
		SubjectIdentifier: map[string]string{"type": "Nip", "value": buyerNIP},
		Permission:        "SelfInvoicing",
		Description:       "Test samofakturowania",
		SubjectDetails:    map[string]string{"fullName": testBuyer().Name},
	}
	body, err := hc.Post(ctx, "/permissions/authorizations/grants", grant, headers)
	if err != nil {
		t.Fatal(err)
	}
	var operation struct {
		ReferenceNumber string `json:"referenceNumber"`
	}
	if err = json.Unmarshal(body, &operation); err != nil {
		t.Fatal(err)
	}

	for {
		body, err = hc.Get(ctx, "/permissions/operations/"+operation.ReferenceNumber, headers)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Status struct {
				Code        int    `json:"code"`
				Description string `json:"description"`
			} `json:"status"`
		}
		if err = json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		const inProgress, done = 100, 200
		switch result.Status.Code {
		case done:
			return
		case inProgress:
			time.Sleep(500 * time.Millisecond)
		default:
			t.Fatalf("grant SelfInvoicing: status %d %s", result.Status.Code, result.Status.Description)
		}
	}
}

// symmetricKeyEncryptionKey asks KSeF for its current public key.
func symmetricKeyEncryptionKey(ctx context.Context, t *testing.T, hc *httpclient.Client) *rsa.PublicKey {
	t.Helper()
	body, err := hc.Get(ctx, "/security/public-key-certificates", nil)
	if err != nil {
		t.Fatal(err)
	}
	var certificates []struct {
		Certificate string    `json:"certificate"`
		ValidFrom   time.Time `json:"validFrom"`
		ValidTo     time.Time `json:"validTo"`
		Usage       []string  `json:"usage"`
	}
	if err := json.Unmarshal(body, &certificates); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range certificates {
		if !slices.Contains(c.Usage, "SymmetricKeyEncryption") || now.Before(c.ValidFrom) || now.After(c.ValidTo) {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(c.Certificate)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if key, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return key
		}
	}
	t.Fatal("KSeF has no RSA key for SymmetricKeyEncryption")
	return nil
}

// madeUpNIP returns a random NIP that begins with 999, which makes it unlikely
// that it belongs to somebody.
func madeUpNIP() string {
	for {
		nip := fmt.Sprintf("999%07d", mathrand.IntN(10_000_000)) //nolint:gosec // not a secret
		if hasNIPCheckDigit(nip) {
			return nip
		}
	}
}

// testEnvironmentOnly refuses requests to anything but the KSeF test environment.
type testEnvironmentOnly struct{}

func (testEnvironmentOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != ksefTestHost {
		return nil, fmt.Errorf("blocked request to %s: only the KSeF test environment may be called", req.URL.Host)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestTestEnvironmentOnly_BlocksOtherHosts(t *testing.T) {
	for _, url := range []string{
		"https://api.ksef.mf.gov.pl/v2", "https://api-demo.ksef.mf.gov.pl/v2",
		"http://api-test.ksef.mf.gov.pl/v2", "https://api-test.ksef.mf.gov.pl.example.com/",
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := (testEnvironmentOnly{}).RoundTrip(req); err == nil {
			_ = resp.Body.Close()
			t.Errorf("%s: not blocked", url)
		}
	}
}
