# ksef-go — Go SDK for Poland's KSeF 2.0 API

[![Go Reference](https://pkg.go.dev/badge/github.com/CodartEU/ksef-go.svg)](https://pkg.go.dev/github.com/CodartEU/ksef-go)
[![CI](https://github.com/CodartEU/ksef-go/actions/workflows/ci.yml/badge.svg)](https://github.com/CodartEU/ksef-go/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> **Status: Alpha — API may change before v1.0**

`ksef-go` is an idiomatic Go library for Poland's National e-Invoicing System
(Krajowy System e-Faktur) 2.0 API. It covers the complete invoice lifecycle
without CGO and without third-party dependencies.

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
| Automatic retry that never sends an invoice twice | ✅ Implemented |
| KSeF public keys from the API | ✅ Implemented |
| Structured logging via `log/slog` | ✅ Implemented |
| Integration tests against KSeF test env | ✅ Implemented |
| Batch session support | 🔜 Planned |
| Access token renewal | 🔜 Planned |

## Requirements

- **Go 1.25.3 or newer.** CI tests 1.25.3 and the latest 1.26 and 1.27.
- No CGO — compiles on all GOOS/GOARCH targets
- No web frameworks or logging libraries

## Installation

```bash
go get github.com/CodartEU/ksef-go
```

## Quick start

This program sends an invoice to the KSeF test environment and saves its UPO, the
official receipt, as `upo.xml`. You need no account: the test environment accepts
made-up companies and self-signed certificates.

```bash
mkdir quickstart && cd quickstart
go mod init example.com/quickstart
go get github.com/CodartEU/ksef-go
# save the program as main.go
go run .
```

```go
package main

import (
    "context"
    "crypto/rand"
    "crypto/rsa"
    "crypto/sha256"
    "fmt"
    "log"
    "os"
    "time"

    "github.com/CodartEU/ksef-go/pkg/ksef"
    "github.com/CodartEU/ksef-go/pkg/ksef/auth"
    ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
    "github.com/CodartEU/ksef-go/pkg/ksef/fa3"
    "github.com/CodartEU/ksef-go/pkg/ksef/invoice"
    "github.com/CodartEU/ksef-go/pkg/ksef/session"
)

const nip = "9990000014" // made up, with a valid check digit

func main() {
    ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
    defer cancel()
    if err := run(ctx); err != nil {
        log.Fatal(err)
    }
}

func run(ctx context.Context) error {
    client, err := ksef.NewClient(ksef.Test)
    if err != nil {
        return err
    }

    // 1. Log in with a certificate. Only the test environment accepts one that
    // you signed yourself.
    certPEM, keyPEM, err := ksefcrypto.GenerateTestCertificateEC(nip)
    if err != nil {
        return err
    }
    login, err := auth.NewXAdESAuthenticator(client).Authenticate(ctx, nip, certPEM, keyPEM)
    if err != nil {
        return err
    }

    // 2. Create a key for the session and encrypt it with the public key of KSeF.
    publicKey, err := client.PublicKey(ctx, ksef.KeyUsageSymmetricKey)
    if err != nil {
        return err
    }
    aesKey, err := ksefcrypto.GenerateAESKey()
    if err != nil {
        return err
    }
    iv := make([]byte, 16)
    if _, err := rand.Read(iv); err != nil {
        return err
    }
    encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, publicKey, aesKey, nil)
    if err != nil {
        return err
    }

    // 3. Open a session.
    sess, err := session.NewManager(client).OpenOnline(ctx, login.AccessToken, session.FormCodeFA3,
        session.EncryptionInfo{
            SymmetricKey:          aesKey,
            InitializationVector:  iv,
            EncryptedSymmetricKey: encryptedKey,
        })
    if err != nil {
        return err
    }
    defer func() {
        if _, err := sess.Terminate(ctx); err != nil {
            log.Print(err)
        }
    }()

    // 4. Build an invoice. KSeF refuses a second one with the same number.
    now := time.Now()
    invoiceXML, err := fa3.NewInvoiceBuilder().
        SetSeller("Moja Firma Sp. z o.o.", nip, fa3.Adres{
            KodKraju: "PL", AdresL1: "ul. Testowa 1, 00-001 Warszawa",
        }).
        SetBuyer(fa3.Buyer{
            Name: "Nabywca S.A.", NIP: "9990000020",
            Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Kupiecka 1, 30-001 Kraków"},
        }).
        SetInvoiceNumber(now.Format("FV/2006/01/02/150405.000")).
        SetDates(now, now).
        AddItem(fa3.LineItem{
            Description: "Usługa doradcza", Unit: "godz.",
            Quantity: "8", UnitNetPrice: "200.00",
            NetValue: "1600.00", VATRate: fa3.Stawka23,
        }).
        BuildXML()
    if err != nil {
        return err
    }

    // 5. Send it, encrypted with the key of the session. If you get an
    // *invoice.OutcomeUnknownError, look the invoice up before you send it again.
    invoices := invoice.NewManager(client)
    sent, err := invoices.SubmitInvoice(ctx, sess, invoiceXML)
    if err != nil {
        return err
    }

    // 6. Wait until KSeF has accepted or rejected it.
    result, err := invoices.PollUntilProcessed(ctx, sess, sent.ReferenceNumber, time.Second)
    if err != nil {
        return err
    }
    if !result.Status.Code.IsAccepted() {
        return fmt.Errorf("invoice rejected: %s %v", result.Status.Description, result.Status.Details)
    }
    fmt.Println("KSeF number:", result.KSeFNumber)

    // 7. Download the UPO.
    upo, err := invoices.DownloadUPO(ctx, sess, sent.ReferenceNumber)
    if err != nil {
        return err
    }
    return os.WriteFile("upo.xml", upo, 0o600)
}
```

[examples/basic/](examples/basic/) and [examples/batch/](examples/batch/) log in
with a KSeF token instead:

```go
tokenKey, err := client.PublicKey(ctx, ksef.KeyUsageToken)
// ...
login, err := auth.NewTokenAuthenticator(client, tokenKey).Authenticate(ctx, nip, token)
```

KSeF has one public key for tokens and another one for the keys of sessions, and
replaces them from time to time. `client.PublicKey` returns the one that is valid
now.

## Certificate authentication (XAdES)

`auth.XAdESAuthenticator` logs in with an X.509 certificate instead of a KSeF
token:

```go
certPEM, _ := os.ReadFile("cert.pem")
keyPEM, _ := os.ReadFile("key.pem")

login, err := auth.NewXAdESAuthenticator(client).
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
| `ksef.WithLogger(l)` | `slog.Default()` | Log method, path, status and duration of each request at debug level; `nil` disables it |
| `ksef.WithRetryConfig(n, d)` | 3 retries, 500 ms base | Retry count and initial back-off delay, see [Repeated requests](#repeated-requests) |

```go
client, err := ksef.NewClient(ksef.Production,
    ksef.WithLogger(slog.Default()),
    ksef.WithRetryConfig(5, time.Second),
)
```

A client only sends requests to the KSeF environment that it was created for. To
test your program without KSeF, pass an `*http.Client` whose transport sends the
requests to your own server, as in the
[example of `WithHTTPClient`](https://pkg.go.dev/github.com/CodartEU/ksef-go/pkg/ksef#example-WithHTTPClient).

`client.Do` sends requests for operations of the API that this SDK does not cover.

## Repeated requests

A request is repeated with exponential backoff if it surely did not reach KSeF, and
after HTTP 429 when the time in `Retry-After` is over. After any other network
error and after HTTP 408 and 5xx, KSeF may have processed the request. Then it is
only repeated if that does no harm:

| Request | Repeated | Reason |
| --- | --- | --- |
| All `GET` requests and `QueryInvoices` | Yes | They change nothing |
| Login (challenge, token or signature, redeem) | Yes | KSeF accepts a challenge and hands out the tokens only once, and refuses the second request |
| `Terminate` | Yes | The session is closed either way |
| `OpenOnline` | No | Every request opens another session |
| `SubmitInvoice` | **No** | KSeF would take the invoice twice and refuse the second one as a duplicate |

Redirects are only followed for `GET` requests.

### Was the invoice sent?

If KSeF may have taken an invoice, but did not confirm it, `SubmitInvoice` returns an
`*invoice.OutcomeUnknownError` with the hash of the invoice. Look the invoice up
before you send it again:

```go
var unknown *invoice.OutcomeUnknownError
if errors.As(err, &unknown) {
    // After this, KSeF does not take the invoice anymore if it is still on its way.
    if _, err := sess.Terminate(ctx); err != nil {
        return err // still unknown
    }
    status, err := invoices.FindInvoice(ctx, sess, unknown.InvoiceHash)
    switch {
    case errors.Is(err, invoice.ErrInvoiceNotFound):
        // KSeF does not have it: send it in a new session.
    case err != nil:
        return err // still unknown
    default:
        // KSeF has it: continue with status.ReferenceNumber.
    }
}
```

After any other error of `SubmitInvoice`, KSeF does not have the invoice.

If you cannot use the session anymore, for example because your program was
restarted or the access token has expired, log in again, open a new session and
search with `QueryInvoices` for the `InvoiceNumber`. Compare `InvoiceHashBase64` with
the hash. This finds accepted invoices only, some seconds after KSeF has accepted
them.

## Running the examples and integration tests

[examples/basic/](examples/basic/) and [examples/batch/](examples/batch/) read these
environment variables:

| Variable | Description |
| --- | --- |
| `KSEF_NIP` | 10-digit NIP of the company that the token belongs to |
| `KSEF_TOKEN` | KSeF token of the test environment |

The integration tests need no account, only `KSEF_INTEGRATION=true`. They make up
NIPs, sign their own certificates and can only reach the test environment:

```bash
KSEF_INTEGRATION=true go test -run Integration ./...
```

## Environments

| Constant | Base URL | Purpose |
| --- | --- | --- |
| `ksef.Test` | `https://api-test.ksef.mf.gov.pl/v2` | Development and testing |
| `ksef.Demo` | `https://api-demo.ksef.mf.gov.pl/v2` | Acceptance testing |
| `ksef.Production` | `https://api.ksef.mf.gov.pl/v2` | Live invoicing |

The test environment needs no registration. Anyone can log in there as any company,
so never send real data to it.

## Package overview

```text
pkg/ksef/           Main entry point: Client, options, environments, public keys, errors
pkg/ksef/auth/      Authentication: TokenAuthenticator, XAdESAuthenticator
pkg/ksef/session/   Online sessions: open, status, terminate
pkg/ksef/invoice/   Invoice operations: submit, find, status, query, download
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
| `ksef.KSeFError` | Any response that is not 2xx, except 429; has the exceptions that KSeF reports |
| `ksef.AuthenticationError` | 401 / 403 response; wraps a `ksef.KSeFError` |
| `ksef.RateLimitError` | 429 Too Many Requests, also after all retries |
| `invoice.OutcomeUnknownError` | KSeF may have taken the invoice, see [Was the invoice sent?](#was-the-invoice-sent) |
| `invoice.ErrInvoiceNotFound` | `FindInvoice` did not find the invoice; test with `errors.Is` |
| `fa3.ValidationError` | The invoice builder refuses an invoice, see [Validation errors](#validation-errors) |

An invoice that KSeF rejects is not an error: check `Status.Code.IsAccepted()` of the
result of `PollUntilProcessed`.

## Rate limits

KSeF limits each operation separately. These are the limits in the
[API contract](testdata/ksef-openapi.json) (`x-rate-limits`) for the operations that
the SDK uses:

| Operation | Per second | Per minute | Per hour |
| --- | --- | --- | --- |
| Login and public keys, each request | 60 | – | – |
| `OpenOnline`, `Terminate` | 100 | 300 | 1200 |
| `SubmitInvoice` | 100 | 300 | 1800 |
| `FindInvoice`, each page of 1000 invoices | 100 | 200 | 2000 |
| `GetInvoiceStatus`, each poll of `PollUntilProcessed` | 300 | 1200 | 12000 |
| `Status` of a session, `DownloadUPO` | 100 | 1200 | 12000 |
| `DownloadInvoice` | 80 | 160 | 640 |
| `QueryInvoices` | 80 | 160 | 200 |

The limits that apply to you can be lower: in December 2026 the test environment
allowed 10 invoices per second, 30 per minute and 180 per hour. Ask KSeF for them
after the login:

```go
limits, err := client.Do(ctx, ksef.Request{
    Method: http.MethodGet, Path: "/rate-limits", AccessToken: login.AccessToken,
})
```

After HTTP 429 the client waits as long as `Retry-After` says, which can be minutes,
and repeats the request. Limit the time with the context. When the retries are used
up, you get a `ksef.RateLimitError`.

## FAQ

**Q: Do I need an account or a real company NIP to try this SDK?**
No. The KSeF test environment accepts any 10-digit NIP with a valid check digit and
certificates that you sign yourself, see [Quick start](#quick-start).

**Q: Can I submit invoices without opening a session first?**
No — the KSeF 2.0 API requires an open online (or batch) session before invoice
submission. A session is created by `session.Manager.OpenOnline()`.

**Q: What happens if I don't terminate a session?**
KSeF closes it at `ValidUntil`, 12 hours after opening. Until then there is no UPO
for the whole session. Always call `sess.Terminate()` or use `defer`; calling it
twice is no error. A session that is closed without invoices gets the status 440
(cancelled).

**Q: How long can I use a session?**
As long as its access token is valid: 15 minutes after the login in the test
environment, see `AccessTokenValidUntil`. The SDK cannot renew it yet. Log in again
and open a new session.

**Q: When is the UPO available?**
The individual invoice UPO is available immediately once the invoice reaches
`invoice.StatusAccepted` (200). The session-level UPO is available once the
session has the status `session.StatusProcessedOK` (200), which happens
asynchronously after `Terminate()`.

**Q: How do I query invoices I've received (as a buyer)?**
Use `invoice.Manager.QueryInvoices()` with `SubjectType: invoice.SubjectBuyer`.
You can filter by date range, invoice type, amount, and more.

**Q: Does this library support XAdES authentication?**
Yes, with RSA and EC keys. See
[Certificate authentication (XAdES)](#certificate-authentication-xades).

**Q: Is concurrent use safe?**
Yes. One `ksef.Client` can serve the whole program, and several goroutines can send
invoices in the same session.

## Examples

- [examples/basic/](examples/basic/) — full round-trip: auth → session → submit → poll → download → UPO
- [examples/batch/](examples/batch/) — one session, multiple invoices, concurrent status polling, UPO of the session

## Contributing

Contributions are welcome. Please open an issue before submitting a pull request
for anything beyond small bug fixes. See [CONTRIBUTING.md](CONTRIBUTING.md) for
the full guide.

## License

[MIT](LICENSE) © 2026 Codart
