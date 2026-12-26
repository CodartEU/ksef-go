// Package main demonstrates the full KSeF invoice lifecycle using ksef-go:
//
//	authenticate → open session → build invoice → submit → poll → download → terminate → UPO
//
// It logs in with a KSeF token. The quick start in the README does the same with
// a certificate and needs no account.
//
// Required environment variables:
//
//	KSEF_NIP    — 10-digit NIP of the company that the token belongs to
//	KSEF_TOKEN  — KSeF token of the test environment
//
// Run:
//
//	KSEF_NIP=9990000014 KSEF_TOKEN=your-token go run ./examples/basic
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	"github.com/CodartEU/ksef-go/pkg/ksef/auth"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
	"github.com/CodartEU/ksef-go/pkg/ksef/fa3"
	"github.com/CodartEU/ksef-go/pkg/ksef/invoice"
	"github.com/CodartEU/ksef-go/pkg/ksef/session"
)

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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// ── Step 1: Create the client ────────────────────────────────────────────
	//
	// All packages of the SDK send their requests with it. At debug level the
	// logger shows every request.

	client, err := ksef.NewClient(ksef.Test, ksef.WithLogger(
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})),
	))
	if err != nil {
		return err
	}

	// ── Step 2: Authenticate ─────────────────────────────────────────────────
	//
	// TokenAuthenticator performs the full KSeF token auth flow:
	//   challenge → encrypt token (RSA-OAEP) → submit → poll → redeem tokens

	tokenKey, err := client.PublicKey(ctx, ksef.KeyUsageToken)
	if err != nil {
		return err
	}
	login, err := auth.NewTokenAuthenticator(client, tokenKey).Authenticate(ctx, nip, token)
	if err != nil {
		return err
	}
	fmt.Printf("Authenticated. Access token valid until %s\n", login.AccessTokenValidUntil.Format(time.RFC3339))

	// ── Step 3: Open an online session ───────────────────────────────────────
	//
	// Invoices are sent within a session and encrypted with its key.

	enc, err := newEncryption(ctx, client)
	if err != nil {
		return err
	}
	sess, err := session.NewManager(client).OpenOnline(ctx, login.AccessToken, session.FormCodeFA3, enc)
	if err != nil {
		return err
	}
	fmt.Printf("Session opened: ref=%s, valid until %s\n", sess.ReferenceNumber, sess.ValidUntil.Format(time.RFC3339))

	// Close the session also if a step below fails. Closing it twice is no error.
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, closeErr := sess.Terminate(closeCtx); closeErr != nil {
			fmt.Fprintf(os.Stderr, "terminate session: %v\n", closeErr)
		}
	}()

	// ── Step 4: Build a FA(3) invoice ────────────────────────────────────────

	invoiceXML, err := buildInvoice(nip)
	if err != nil {
		return err
	}
	fmt.Printf("Invoice built (%d bytes of XML)\n", len(invoiceXML))

	// ── Step 5: Submit the invoice ───────────────────────────────────────────
	//
	// If the error is an *invoice.OutcomeUnknownError, KSeF may have taken the
	// invoice. See the README for what to do before you send it again.

	invoices := invoice.NewManager(client)
	submitted, err := invoices.SubmitInvoice(ctx, sess, invoiceXML)
	if err != nil {
		return err
	}
	fmt.Printf("Invoice submitted: ref=%s\n", submitted.ReferenceNumber)

	// ── Step 6: Poll until processed ─────────────────────────────────────────

	status, err := invoices.PollUntilProcessed(ctx, sess, submitted.ReferenceNumber, time.Second)
	if err != nil {
		return err
	}
	if !status.Status.Code.IsAccepted() {
		return fmt.Errorf("invoice rejected (status %d): %s, details: %v",
			status.Status.Code, status.Status.Description, status.Status.Details)
	}
	fmt.Printf("Invoice accepted!\n  KSeF number: %s\n  Invoice number: %s\n", status.KSeFNumber, status.InvoiceNumber)

	// ── Step 7: Download the invoice from the repository ─────────────────────

	stored, err := download(ctx, invoices, sess, status.KSeFNumber)
	if err != nil {
		return err
	}
	fmt.Printf("Invoice downloaded from repository (%d bytes)\n", len(stored))

	// ── Step 8: Terminate the session ────────────────────────────────────────
	//
	// KSeF then creates the UPO of the whole session, see examples/batch.

	closed, err := sess.Terminate(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Session terminated: status=%d (%s)\n", closed.Status.Code, closed.Status.Description)

	// ── Step 9: Download the UPO of the invoice ──────────────────────────────
	//
	// UPO (Urzędowe Potwierdzenie Odbioru) is the official receipt confirming
	// that KSeF accepted the invoice. It is available as soon as the invoice is
	// accepted, also before the session is closed.

	upo, err := invoices.DownloadUPO(ctx, sess, submitted.ReferenceNumber)
	if err != nil {
		return err
	}
	if err := os.WriteFile("upo.xml", upo, 0o600); err != nil { //nolint:gosec // fixed name
		return err
	}
	fmt.Println("UPO saved to upo.xml")
	return nil
}

// newEncryption creates the key of a session. KSeF gets it encrypted with its
// public key.
func newEncryption(ctx context.Context, client *ksef.Client) (session.EncryptionInfo, error) {
	var enc session.EncryptionInfo
	publicKey, err := client.PublicKey(ctx, ksef.KeyUsageSymmetricKey)
	if err != nil {
		return enc, err
	}
	if enc.SymmetricKey, err = ksefcrypto.GenerateAESKey(); err != nil {
		return enc, err
	}
	enc.InitializationVector = make([]byte, 16)
	if _, err = rand.Read(enc.InitializationVector); err != nil {
		return enc, err
	}
	enc.EncryptedSymmetricKey, err = rsa.EncryptOAEP(sha256.New(), rand.Reader, publicKey, enc.SymmetricKey, nil)
	return enc, err
}

// buildInvoice builds an invoice with a new number. Amounts are decimal strings;
// the builder computes VAT and the totals. If something is wrong, the error is a
// *fa3.ValidationError with all problems.
func buildInvoice(sellerNIP string) ([]byte, error) {
	now := time.Now()
	return fa3.NewInvoiceBuilder().
		SetSeller("Moja Firma Sp. z o.o.", sellerNIP, fa3.Adres{
			KodKraju: "PL", AdresL1: "ul. Testowa 1, 00-001 Warszawa",
		}).
		SetBuyer(fa3.Buyer{
			Name: "Kontrahent Sp. z o.o.", NIP: "9999999999",
			Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Przykładowa 10, 30-001 Kraków"},
		}).
		SetInvoiceNumber(now.Format("FV/2006/01/02/150405.000")).
		SetDates(now, now).
		SetPayment(fa3.PlatnoscPrzelew, now.AddDate(0, 0, 14), "PL61109010140000071219812874").
		AddItem(fa3.LineItem{
			Description: "Usługa programistyczna", Unit: "godz.",
			Quantity: "8", UnitNetPrice: "200.00", NetValue: "1600.00", VATRate: fa3.Stawka23,
		}).
		AddItem(fa3.LineItem{
			Description: "Licencja na oprogramowanie", Unit: "szt.",
			Quantity: "1", UnitNetPrice: "500.00", NetValue: "500.00", VATRate: fa3.Stawka23,
		}).
		BuildXML()
}

// download waits until an accepted invoice is available in the repository, which
// takes some seconds.
func download(
	ctx context.Context, invoices *invoice.Manager, sess *session.OnlineSession, ksefNumber string,
) ([]byte, error) {
	const notYetAvailable = 21165
	for {
		doc, err := invoices.DownloadInvoice(ctx, sess, ksefNumber)
		var ksefErr *ksef.KSeFError
		if !errors.As(err, &ksefErr) || len(ksefErr.Exceptions) == 0 ||
			ksefErr.Exceptions[0].ExceptionCode != notYetAvailable {
			return doc, err
		}
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
