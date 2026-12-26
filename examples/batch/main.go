// Package main demonstrates how to send several invoices using ksef-go.
//
// It opens one online session, submits the invoices, polls all of them
// concurrently, then terminates the session and waits for the UPO of the whole
// session. It does not use the batch sessions of KSeF, which take an archive of
// invoices.
//
// Required environment variables:
//
//	KSEF_NIP    — 10-digit NIP of the company that the token belongs to
//	KSEF_TOKEN  — KSeF token of the test environment
//
// Run:
//
//	KSEF_NIP=9990000014 KSEF_TOKEN=your-token go run ./examples/batch
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/auth"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
	"github.com/CodartEU/ksef-go/pkg/ksef/fa3"
	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

// invoiceSpec describes a single invoice to submit.
type invoiceSpec struct {
	number       string
	buyerName    string
	buyerNIP     string
	description  string
	quantity     string
	unitNetPrice string
	netValue     string
}

func main() {
	nip, token := os.Getenv("KSEF_NIP"), os.Getenv("KSEF_TOKEN")
	if nip == "" || token == "" {
		log.Fatal("set KSEF_NIP and KSEF_TOKEN")
	}
	if err := run(nip, token); err != nil {
		log.Fatal(err)
	}
}

func run(nip, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	client, err := ksef.NewClient(ksef.Test)
	if err != nil {
		return err
	}
	sess, err := openSession(ctx, client, nip, token)
	if err != nil {
		return err
	}
	fmt.Printf("Session opened: ref=%s\n", sess.ReferenceNumber)

	// Close the session also if a step below fails. Closing it twice is no error.
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, closeErr := sess.Terminate(closeCtx); closeErr != nil {
			fmt.Fprintf(os.Stderr, "terminate session: %v\n", closeErr)
		}
	}()

	// ── Submit all invoices ──────────────────────────────────────────────────

	now := time.Now()
	specs := []invoiceSpec{
		{invoiceNumber(now, 1), "Alpha Sp. z o.o.", "1111111111", "Wdrożenie systemu", "1", "5000.00", "5000.00"},
		{invoiceNumber(now, 2), "Beta S.A.", "2222222222", "Usługi konsultingowe", "20", "150.00", "3000.00"},
		{invoiceNumber(now, 3), "Gamma Sp. k.", "3333333333", "Licencja roczna", "1", "1200.00", "1200.00"},
	}
	invoices := invoice.NewManager(client)
	references := make([]string, len(specs))
	for i, spec := range specs {
		if references[i], err = submit(ctx, invoices, sess, nip, spec, now); err != nil {
			return fmt.Errorf("invoice %s: %w", spec.number, err)
		}
		fmt.Printf("  Submitted %s → ref=%s\n", spec.number, references[i])
	}

	// ── Poll all invoices concurrently ───────────────────────────────────────

	var wg sync.WaitGroup
	for i, spec := range specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, pollErr := invoices.PollUntilProcessed(ctx, sess, references[i], time.Second)
			switch {
			case pollErr != nil:
				fmt.Fprintf(os.Stderr, "  ERROR polling %s: %v\n", spec.number, pollErr)
			case status.Status.Code.IsAccepted():
				fmt.Printf("  ACCEPTED %s → KSeF: %s\n", spec.number, status.KSeFNumber)
			default:
				fmt.Printf("  REJECTED %s → status=%d: %s (details: %v)\n",
					spec.number, status.Status.Code, status.Status.Description, status.Status.Details)
			}
		}()
	}
	wg.Wait()

	// ── Terminate the session and wait for its UPO ───────────────────────────

	status, err := sess.Terminate(ctx)
	if err != nil {
		return err
	}
	for status.Status.Code == session.StatusClosed {
		time.Sleep(time.Second)
		if status, err = sess.Status(ctx); err != nil {
			return err
		}
	}
	fmt.Printf("Session processed: status=%d (%s)\n", status.Status.Code, status.Status.Description)
	if status.UPO != nil {
		for i, page := range status.UPO.Pages {
			fmt.Printf("  UPO page %d: %s (expires %s)\n", i+1, page.DownloadURL, page.ExpiresAt.Format(time.RFC3339))
		}
	}
	return nil
}

// openSession logs in with a KSeF token and opens a session with a new key.
func openSession(ctx context.Context, client *ksef.Client, nip, token string) (*session.OnlineSession, error) {
	tokenKey, err := client.PublicKey(ctx, ksef.KeyUsageToken)
	if err != nil {
		return nil, err
	}
	login, err := auth.NewTokenAuthenticator(client, tokenKey).Authenticate(ctx, nip, token)
	if err != nil {
		return nil, err
	}

	symmetricKeyKey, err := client.PublicKey(ctx, ksef.KeyUsageSymmetricKey)
	if err != nil {
		return nil, err
	}
	aesKey, err := ksefcrypto.GenerateAESKey()
	if err != nil {
		return nil, err
	}
	iv := make([]byte, 16)
	if _, err = rand.Read(iv); err != nil {
		return nil, err
	}
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, symmetricKeyKey, aesKey, nil)
	if err != nil {
		return nil, err
	}
	return session.NewManager(client).OpenOnline(ctx, login.AccessToken, session.FormCodeFA3, session.EncryptionInfo{
		SymmetricKey:          aesKey,
		InitializationVector:  iv,
		EncryptedSymmetricKey: encryptedKey,
	})
}

// submit builds and sends an invoice and returns its reference number. If the
// error is an *invoice.OutcomeUnknownError, KSeF may have taken the invoice. See
// the README for what to do before you send it again.
func submit(
	ctx context.Context, invoices *invoice.Manager, sess *session.OnlineSession,
	nip string, spec invoiceSpec, now time.Time,
) (string, error) {
	doc, err := buildInvoice(nip, spec, now)
	if err != nil {
		return "", err
	}
	submitted, err := invoices.SubmitInvoice(ctx, sess, doc)
	if err != nil {
		return "", err
	}
	return submitted.ReferenceNumber, nil
}

// buildInvoice constructs FA(3) XML for a single invoice spec.
func buildInvoice(sellerNIP string, spec invoiceSpec, now time.Time) ([]byte, error) {
	return fa3.NewInvoiceBuilder().
		SetSeller("Moja Firma Sp. z o.o.", sellerNIP, fa3.Adres{
			KodKraju: "PL", AdresL1: "ul. Testowa 1, 00-001 Warszawa",
		}).
		SetBuyer(fa3.Buyer{
			Name: spec.buyerName, NIP: spec.buyerNIP,
			Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Kupiecka 1, 00-002 Warszawa"},
		}).
		SetInvoiceNumber(spec.number).
		SetDates(now, now).
		SetPayment(fa3.PlatnoscPrzelew, now.AddDate(0, 0, 14), "PL61109010140000071219812874").
		AddItem(fa3.LineItem{
			Description: spec.description, Unit: "szt.",
			Quantity: spec.quantity, UnitNetPrice: spec.unitNetPrice, NetValue: spec.netValue,
			VATRate: fa3.Stawka23,
		}).
		BuildXML()
}

// invoiceNumber generates a unique invoice number for the given position.
func invoiceNumber(now time.Time, position int) string {
	return fmt.Sprintf("%s/%d", now.Format("FV/2006/01/02/150405.000"), position)
}
