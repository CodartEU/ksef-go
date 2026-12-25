# ksef-go — Go SDK for Poland's KSeF 2.0 API

[![Go Reference](https://pkg.go.dev/badge/github.com/CodartEU/ksef-go.svg)](https://pkg.go.dev/github.com/CodartEU/ksef-go)
[![CI](https://github.com/CodartEU/ksef-go/actions/workflows/ci.yml/badge.svg)](https://github.com/CodartEU/ksef-go/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> **Status: Alpha — API may change before v1.0**

`ksef-go` is an idiomatic Go library for Poland's National e-Invoicing System
(Krajowy System e-Faktur) 2.0 API. It covers the complete invoice lifecycle
without CGO and with minimal third-party dependencies.

## Features

| Feature | Status |
| --- | --- |
| Token authentication (KSeF API token) | ✅ Implemented |
| XAdES certificate-based authentication (RSA and EC keys) | ✅ Implemented |
| AES-256-CBC invoice payload encryption | ✅ Implemented |
| RSA-OAEP symmetric key wrapping | ✅ Implemented |
| Online session open / terminate | ✅ Implemented |
| Invoice submission within a session | ✅ Implemented |
| Invoice status polling (exponential backoff) | ✅ Implemented |
| Invoice query with rich filtering | ✅ Implemented |
| Invoice XML download from repository | ✅ Implemented |
| UPO (official receipt) download | ✅ Implemented |
| FA(3) invoice builder: invoices (VAT) and corrections (KOR), with exact totals and validation | ✅ Implemented |
| FA(3) advance payment and settlement invoices, gross prices | 🔜 Planned |
| Automatic retry with exponential backoff | ✅ Implemented |
| Structured logging via `log/slog` | ✅ Implemented |
| Integration tests against KSeF test env | ✅ Implemented |
| Batch session support | 🔜 Planned |
| Invoice refresh (token renewal) | 🔜 Planned |

## Requirements

- **Go 1.26+**
- No CGO — compiles on all GOOS/GOARCH targets
- No web frameworks or logging libraries

## Installation

```bash
go get github.com/CodartEU/ksef-go
```

## Quick start

The example below performs the full invoice round-trip against the KSeF test
environment. See [examples/basic/](examples/basic/) and
[examples/batch/](examples/batch/) for complete, runnable versions.

```go
package main

import (
    "context"
    "crypto/rand"
    "crypto/rsa"
    "crypto/sha256"
    "fmt"
    "log"
    "net/http"
    "os"
    "time"

    "github.com/CodartEU/ksef-go/internal/httpclient"
    ksef "github.com/CodartEU/ksef-go/pkg/ksef"
    "github.com/CodartEU/ksef-go/pkg/ksef/auth"
    ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
    "github.com/CodartEU/ksef-go/pkg/ksef/fa3"
    "github.com/CodartEU/ksef-go/pkg/ksef/invoice"
    "github.com/CodartEU/ksef-go/pkg/ksef/session"
)

func main() {
    ctx := context.Background()

    // 1. Wire up the HTTP client for the KSeF test environment.
    hc := httpclient.New(
        ksef.Test.BaseURL(),
        &http.Client{Timeout: 30 * time.Second},
        nil, // logger — pass slog.Default() to enable debug output
        httpclient.DefaultRetryConfig,
    )

    // 2. Load the KSeF environment RSA public key (encrypt token/AES key).
    pubKeyPEM, _ := os.ReadFile("testdata/ksef-test-public-key.pem")
    pubKey, _ := ksefcrypto.LoadPublicKeyFromPEM(pubKeyPEM)

    // 3. Authenticate with a KSeF API token.
    authResult, err := auth.NewTokenAuthenticator(hc, pubKey).
        Authenticate(ctx, "9990000014" /* NIP */, os.Getenv("KSEF_TOKEN"))
    if err != nil {
        log.Fatal(err)
    }

    // 4. Prepare per-session AES-256 encryption.
    aesKey, _ := ksefcrypto.GenerateAESKey()
    iv := make([]byte, 16)
    rand.Read(iv)
    encKey, _ := rsa.EncryptOAEP(sha256.New(), rand.Reader, pubKey, aesKey, nil)

    enc := session.EncryptionInfo{
        SymmetricKey:          aesKey,
        InitializationVector:  iv,
        EncryptedSymmetricKey: encKey,
    }

    // 5. Open an online session.
    sess, err := session.NewManager(hc).
        OpenOnline(ctx, authResult.AccessToken, session.FormCodeFA3, enc)
    if err != nil {
        log.Fatal(err)
    }
    defer sess.Terminate(ctx) //nolint:errcheck

    // 6. Build a FA(3) invoice.
    invoiceXML, err := fa3.NewInvoiceBuilder().
        SetSeller("Moja Firma Sp. z o.o.", "9990000014", fa3.Adres{
            KodKraju: "PL", AdresL1: "ul. Testowa 1, 00-001 Warszawa",
        }).
        SetBuyer(fa3.Buyer{
            Name: "Nabywca S.A.", NIP: "9990000020",
            Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Kupiecka 1, 30-001 Kraków"},
        }).
        SetInvoiceNumber("FV/2026/001").
        SetDates(time.Now(), time.Now()).
        AddItem(fa3.LineItem{
            Description: "Usługa doradcza", Unit: "godz.",
            Quantity: "8", UnitNetPrice: "200.00",
            NetValue: "1600.00", VATRate: fa3.Stawka23,
        }).
        BuildXML()
    if err != nil {
        log.Fatal(err)
    }

    // 7. Submit the invoice — it is encrypted automatically with the session key.
    invMgr := invoice.NewManager(hc)
    result, err := invMgr.SubmitInvoice(ctx, sess, invoiceXML)
    if err != nil {
        log.Fatal(err)
    }

    // 8. Poll until KSeF assigns a permanent KSeF number.
    status, err := invMgr.PollUntilProcessed(ctx, sess, result.ReferenceNumber, 3*time.Second)
    if err != nil {
        log.Fatal(err)
    }
    if !status.Status.Code.IsAccepted() {
        log.Fatalf("invoice rejected: %s", status.Status.Description)
    }
    fmt.Printf("Accepted! KSeF number: %s\n", status.KSeFNumber)
}
```

## Certificate authentication (XAdES)

`auth.XAdESAuthenticator` logs in with an X.509 certificate instead of a KSeF
token:

```go
certPEM, _ := os.ReadFile("cert.pem")
keyPEM, _ := os.ReadFile("key.pem")

authResult, err := auth.NewXAdESAuthenticator(hc).
    Authenticate(ctx, "9990000014" /* NIP */, certPEM, keyPEM)
```

| Key | Signature algorithm |
| --- | --- |
| EC P-256 (recommended by KSeF), EC P-384 | ECDSA with SHA-256 |
| RSA, at least 2048 bits | RSA PKCS#1 v1.5 with SHA-256 |

The private key can be in PKCS#8 (`PRIVATE KEY`), PKCS#1 (`RSA PRIVATE KEY`) or
SEC 1 (`EC PRIVATE KEY`) format. Decrypt a password-protected key first, for
example with `openssl pkey -in key.pem -out decrypted.pem`.

The two steps are also available separately in `pkg/ksef/crypto`:

- `LoadCertificateAndKeyFromPEM` parses the certificate and key and checks that
  they belong together and that KSeF accepts them. It does not check whether the
  certificate has expired.
- `SignXML` signs an `AuthTokenRequest` document. It takes any `crypto.Signer`,
  so the key can also be in an HSM.

Both wrap one of these errors if the key cannot be used; test for them with
`errors.Is`:

| Error | Reason |
| --- | --- |
| `crypto.ErrEncryptedPrivateKey` | The key is password-protected (`LoadCertificateAndKeyFromPEM` only) |
| `crypto.ErrUnsupportedKey` | Key type, curve or size that is not in the table above |
| `crypto.ErrKeyMismatch` | The key does not belong to the certificate |

For the KSeF test environment, which accepts self-signed certificates,
`crypto.GenerateTestCertificateEC(nip)` and `crypto.GenerateTestCertificate(nip)`
create a certificate with an EC P-256 or RSA-2048 key.

## Configuration options

`ksef.NewClient` accepts zero or more functional options:

| Option | Default | Description |
| --- | --- | --- |
| `ksef.WithHTTPClient(hc)` | 30 s timeout | Replace the underlying `*http.Client` |
| `ksef.WithLogger(l)` | `slog.Default()` | Structured logger for debug output |
| `ksef.WithRetryConfig(n, d)` | 3 retries, 500 ms base | Retry count and initial back-off delay |

```go
client, err := ksef.NewClient(ksef.Production,
    ksef.WithLogger(slog.Default()),
    ksef.WithRetryConfig(5, time.Second),
)
```

## Environment variables reference

The examples and integration tests read the following environment variables:

**Basic example** (`examples/basic/`):

| Variable | Required | Description |
| --- | --- | --- |
| `KSEF_NIP` | Yes | 10-digit NIP registered in the KSeF environment |
| `KSEF_TOKEN` | Yes | KSeF API token for token-based authentication |
| `KSEF_PUBKEY_PATH` | No | Path to KSeF environment RSA public key PEM (defaults to `testdata/ksef-test-public-key.pem`) |

**Integration tests** (`pkg/ksef/integration_test.go`):

| Variable | Required | Description |
| --- | --- | --- |
| `KSEF_INTEGRATION` | Yes | Must be set to `true` to enable integration tests |
| `KSEF_TEST_NIP` | Yes | 10-digit NIP registered in the KSeF test environment |
| `KSEF_TEST_TOKEN` | Yes* | KSeF API token for token-based authentication |
| `KSEF_TEST_CERT_PATH` | Yes* | Path to PEM certificate for XAdES authentication |
| `KSEF_TEST_KEY_PATH` | Yes* | Path to PEM private key for XAdES authentication |

\* At least one credential set (`KSEF_TEST_TOKEN` or cert+key pair) must be provided.

The integration test of the invoice builder (`pkg/ksef/fa3/integration_test.go`)
only needs `KSEF_INTEGRATION=true`. It makes up NIPs, signs its own certificates
and sends an invoice of every supported kind to the test environment.

## Environments

| Constant | Base URL | Purpose |
| --- | --- | --- |
| `ksef.Test` | `https://api-test.ksef.mf.gov.pl/v2` | Development and testing |
| `ksef.Demo` | `https://api-demo.ksef.mf.gov.pl/v2` | Acceptance testing |
| `ksef.Production` | `https://api.ksef.mf.gov.pl/v2` | Live invoicing |

Register a test account at the
[KSeF test environment portal](https://ksef-test.mf.gov.pl) to obtain a test NIP
and API token.

## Package overview

```text
pkg/ksef/           Main entry point — NewClient, Environment, Option
pkg/ksef/auth/      Authentication: TokenAuthenticator, XAdESAuthenticator
pkg/ksef/session/   Session management: Manager, OnlineSession
pkg/ksef/invoice/   Invoice operations: submit, status, query, download
pkg/ksef/fa3/       FA(3) invoice schema: builder with validation, types, marshal
pkg/ksef/crypto/    Cryptography helpers: AES-256-CBC, RSA-OAEP, XAdES
```

## FA(3) invoice builder

```go
inv, err := fa3.NewInvoiceBuilder().
    SetSeller("Sprzedawca Sp. z o.o.", "9990000014", fa3.Adres{
        KodKraju: "PL", AdresL1: "ul. Przykładowa 1, 00-001 Warszawa",
    }).
    SetBuyer(fa3.Buyer{
        Name: "Nabywca S.A.", NIP: "9990000020",
        Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Kupiecka 1, 30-001 Kraków"},
    }).
    SetInvoiceNumber("FV/2026/001").
    SetDates(time.Now(), time.Now()). // date of issue, date of supply
    SetPayment(fa3.PlatnoscPrzelew, time.Now().AddDate(0, 0, 14), "PL61109010140000071219812874").
    AddItem(fa3.LineItem{
        Description: "Towar A", Unit: "szt.",
        Quantity: "10", UnitNetPrice: "100.00", NetValue: "1000.00",
        VATRate: fa3.Stawka23,
    }).
    AddItem(fa3.LineItem{
        Description: "Towar B", Unit: "szt.",
        Quantity: "5", UnitNetPrice: "50.00", NetValue: "250.00",
        VATRate: fa3.Stawka8,
    }).
    Build() // returns (*fa3.Faktura, error); BuildXML returns the XML
```

The builder supports invoices of the types VAT and KOR. It returns an error for
advance payment and settlement invoices (ZAL, ROZ), gross prices (art. 106e
ust. 7 and 8) and the flat rate for taxis. It always states that the invoice is
not a triangular transaction, a margin scheme or a supply of new means of
transport. If one of these applies, change the `*fa3.Faktura` before
`fa3.MarshalXML`: its types have all elements of the schema.

> The builder checks the structure of an invoice and its arithmetic. It does not
> check whether you chose the right rate, exemption or kind of correction, or
> whether annex 15 lists the goods or services.

### Amounts

Amounts are decimal strings such as `"1234.50"` and are computed exactly.
Anything that the patterns of the schema refuse, for example `"1234,50"`, is an
error. Results are rounded to 2 decimal places, half away from zero.

- `NetValue` is required. If quantity and unit price are given, it must be their
  product less `Discount`, which is for the whole line.
- VAT is computed from the sum of the net values of each rate. With
  `SetVATPerLine(true)` it is computed for each line and then added up (art. 106e
  ust. 10).
- `P_15` is the sum of the `P_13` and `P_14` fields as they are printed.
- With `ExpectTotals(fa3.Totals{Net: "1250.00", VAT: "250.00", Gross: "1500.00"})`
  the invoice is refused if your own totals differ.

### VAT rates

| Constant | `P_12` | Net in | Meaning and what else is needed |
| --- | --- | --- | --- |
| `fa3.Stawka23`, `fa3.Stawka22` | `23`, `22` | `P_13_1` | Standard rate |
| `fa3.Stawka8`, `fa3.Stawka7` | `8`, `7` | `P_13_2` | First reduced rate |
| `fa3.Stawka5` | `5` | `P_13_3` | Second reduced rate |
| `fa3.Stawka0KR` | `0 KR` | `P_13_6_1` | 0% on domestic supplies |
| `fa3.Stawka0WDT` | `0 WDT` | `P_13_6_2` | 0% on intra-Community supplies of goods |
| `fa3.Stawka0EX` | `0 EX` | `P_13_6_3` | 0% on exports of goods |
| `fa3.StawkaZW` | `zw` | `P_13_7` | Exempt; needs `SetExemption` with the legal basis |
| `fa3.StawkaNPI` | `np I` | `P_13_8` | Supply outside Poland; needs `SetReverseCharge(true)` or `(false)` |
| `fa3.StawkaNPII` | `np II` | `P_13_9` | Services under art. 100 ust. 1 pkt 4; sets `P_18` |
| `fa3.StawkaOO` | `oo` | `P_13_10` | Domestic reverse charge; sets `P_18` |
| `fa3.Stawka4`, `fa3.Stawka3` | `4`, `3` | – | Not supported |

### Split payment, cash method and self-billing

These annotations are "no" unless you set them:

| Method | Field | Meaning |
| --- | --- | --- |
| `SetSplitPayment(true)` | `P_18A` | Mandatory split payment ("mechanizm podzielonej płatności") |
| `SetCashMethod(true)` | `P_16` | Cash method ("metoda kasowa") |
| `SetSelfBilling(true)` | `P_17` | The buyer issues the invoice in the name of the seller ("samofakturowanie") |

Set `Annex15: true` on a `fa3.LineItem` with goods or services listed in annex 15
of the VAT Act (`P_12_Zal_15`). If an invoice (VAT) in PLN has such a line and
`P_15` is above 15000.00, `Build` returns a `fa3.CodeRequired` for
`Fa/Adnotacje/P_18A` unless split payment is set. The rule does not depend on the
buyer, although the schema limits it to supplies to taxable persons.

In a foreign currency and on corrections the builder does not check this, and you
have to decide: the limit is an equivalent in PLN, and `P_15` of a correction is
only a difference. Split payment without a line of annex 15 is allowed.

KSeF accepts a self-billed invoice only in a session of the buyer, who needs the
permission `SelfInvoicing` of the seller.

### Buyers

A `fa3.Buyer` has exactly one of these identifiers: `NIP`; `EUPrefix` and
`EUVATNumber`; `ID` with an optional `IDCountry`; or `NoID: true`. Set `JST` or
`GV` if the invoice concerns a subunit of a local government or a member of a
VAT group.

### Foreign currencies

```go
b.SetCurrency("EUR").SetExchangeRate("4.2512") // PLN for 1 EUR
```

The exchange rate is required if the invoice has Polish VAT. It is printed on the
lines with VAT, and the VAT of each rate is converted to PLN (`P_14_1W`, `P_14_2W`,
`P_14_3W`).

### Corrections

```go
b.CorrectInvoice(fa3.CorrectedInvoice{
    Number:     "FV/2026/001",
    IssueDate:  issued,
    KSeFNumber: "9990000014-20260302-0123456789AB-CD", // or OutsideKSeF: true
    Reason:     "Zwrot towaru",
    Type:       fa3.KorektaDataKorekty,
}).CorrectItem(before, after)
```

`CorrectItem` adds a line in the state before and after the correction, and
`AddItem` a line that the original did not have. The totals are the differences
between both states. List all lines of the original that have an affected rate,
also those that do not change: VAT is rounded once per rate, so the difference
could be wrong by a grosz otherwise. Data of the seller and the buyer cannot be
corrected.

### Payment methods

| Constant | Method |
| --- | --- |
| `fa3.PlatnoscGotowka` | Cash |
| `fa3.PlatnoscKarta` | Card |
| `fa3.PlatnoscBon` | Voucher |
| `fa3.PlatnoscCzek` | Check |
| `fa3.PlatnoscKredyt` | Credit |
| `fa3.PlatnoscPrzelew` | Bank transfer |
| `fa3.PlatnoscMobilna` | Mobile payment |

### Validation errors

`Build` reports everything that is wrong at once, in a `*fa3.ValidationError`:

```go
var invalid *fa3.ValidationError
if errors.As(err, &invalid) {
    for _, e := range invalid.Errors {
        fmt.Println(e.Code, e.Field, e.Line, e.Message)
        // invalid Fa/FaWiersz/P_11 1 must be a decimal number like 1234.50 ...
    }
}
```

`Field` is the path in the schema and `Line` the number of the invoice line, or 0.

| Code | Meaning |
| --- | --- |
| `fa3.CodeRequired` | A value is missing |
| `fa3.CodeInvalid` | The schema refuses the value, or the check digit of a NIP is wrong |
| `fa3.CodeUnsupported` | The schema allows it, but the builder does not support it |
| `fa3.CodeConflict` | The value contradicts another one |
| `fa3.CodeMismatch` | An amount differs from the computed one; see `Given` and `Computed` |

## Error handling

All errors returned by this library are either plain `error` values or typed
errors that can be inspected with `errors.As`:

```go
var ksefErr *ksef.KSeFError
if errors.As(err, &ksefErr) {
    for _, ex := range ksefErr.Exceptions {
        fmt.Printf("KSeF exception: %s (code %d)\n",
            ex.ExceptionDescription, ex.ExceptionCode)
    }
}

var rateLimitErr *ksef.RateLimitError
if errors.As(err, &rateLimitErr) {
    fmt.Printf("rate limited, retry after: %v\n", rateLimitErr.RetryAfter)
}
```

| Error type | Trigger |
| --- | --- |
| `ksef.KSeFError` | Non-2xx KSeF API response with exception body |
| `ksef.AuthenticationError` | 401 / 403 response |
| `ksef.SessionError` | Session state violation |
| `ksef.ValidationError` | Client-side or server-side validation failure |
| `ksef.RateLimitError` | 429 Too Many Requests |
| `fa3.ValidationError` | The invoice builder refuses an invoice, see [Validation errors](#validation-errors) |

## Rate limits

| Environment | General | Per minute | Per hour |
| --- | --- | --- | --- |
| Production | 100 req/s | 300 req/min | 1200 req/h |
| Test | 1000 req/s | 3000 req/min | 12000 req/h |

The HTTP client automatically retries `429` responses, honouring the
`Retry-After` header when present.

## FAQ

**Q: Do I need a real company NIP to use this SDK?**
No — the KSeF test environment accepts any 10-digit NIP with a valid check digit. Register a
test account at [ksef-test.mf.gov.pl](https://ksef-test.mf.gov.pl) to get credentials.

**Q: Can I submit invoices without opening a session first?**
No — the KSeF 2.0 API requires an open online (or batch) session before invoice
submission. A session is created by `session.Manager.OpenOnline()` and must be
terminated when done.

**Q: What happens if I don't terminate a session?**
KSeF automatically cancels sessions that are idle for longer than ~30 minutes
(status 440 — Cancelled). Invoices submitted to a cancelled session are not
accepted. Always call `sess.Terminate()` or use `defer`.

**Q: When is the UPO available?**
The individual invoice UPO is available immediately once the invoice reaches
`invoice.StatusAccepted` (200). The session-level UPO is available once the
session transitions to `session.StatusProcessedOK` (200), which happens
asynchronously after `Terminate()`.

**Q: How do I query invoices I've received (as a buyer)?**
Use `invoice.Manager.QueryInvoices()` with `SubjectType: invoice.SubjectBuyer`.
You can filter by date range, invoice type, amount, and more.

**Q: Does this library support XAdES authentication?**
Yes, with RSA and EC keys. See
[Certificate authentication (XAdES)](#certificate-authentication-xades).

**Q: Is concurrent use safe?**
The internal HTTP client (`httpclient.Client`) is safe for concurrent use.
`session.OnlineSession` is **not** safe for concurrent use — submit invoices
sequentially within a session.

## Examples

- [examples/basic/](examples/basic/) — full round-trip: auth → session → submit → poll → download → UPO
- [examples/batch/](examples/batch/) — one session, multiple invoices, concurrent status polling

## Contributing

Contributions are welcome. Please open an issue before submitting a pull request
for anything beyond small bug fixes. See [CONTRIBUTING.md](CONTRIBUTING.md) for
the full guide.

## License

[MIT](LICENSE) © 2026 Codart
