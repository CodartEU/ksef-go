# CLAUDE.md

## Project: ksef-go

A Go SDK for Poland's National e-Invoicing System (KSeF) 2.0 API.

### What this project is

An open-source Go library that provides a clean, idiomatic Go interface to the
KSeF 2.0 API. It handles authentication, session management, invoice submission,
invoice retrieval, encryption, and FA(3) XML generation/validation.

This is NOT an application — it's a library consumed by other Go programs.

### Tech stack and constraints

- **Language:** Go 1.25.3 (`go.mod`) is the oldest supported version. CI tests it and the
  latest 1.26 and 1.27; README, CONTRIBUTING.md and `ci.yml` must name the same versions
- **Dependencies:** MINIMAL. Prefer stdlib over third-party packages.
  - `encoding/xml` for XML handling
  - `crypto/*` packages for AES, RSA, X509, XAdES
  - `net/http` for HTTP client (no third-party HTTP clients)
  - `encoding/json` for JSON (only in examples/tests)
  - ALLOWED third-party: `github.com/beevik/etree` for complex XML manipulation if stdlib is insufficient
  - ALLOWED third-party: `golang.org/x/crypto` if needed for specific crypto operations
  - NO other third-party dependencies without explicit approval
- **No CGO:** Must compile without CGO for easy cross-compilation
- **Test framework:** stdlib `testing` package only. No testify, no gomega.

### Architecture
ksef-go/
├── pkg/ksef/            # Public API — what users import
│   ├── client.go        # Client, NewClient(); the other packages take a *Client
│   ├── request.go       # Client.Do: one request, typed errors
│   ├── publickey.go     # Client.PublicKey: current keys of KSeF
│   ├── options.go       # Functional options for client config
│   ├── environment.go   # Environment enum (Test, Demo, Production)
│   ├── errors.go        # Error types
│   ├── auth/            # Authentication
│   │   ├── login.go     # Steps that all kinds of login share, AuthResult
│   │   ├── token.go     # Token-based auth
│   │   └── xades.go     # XAdES signature auth
│   ├── session/         # KSeF session management
│   │   ├── online.go    # Online sessions
│   │   └── types.go     # Session types
│   ├── invoice/         # Invoice operations
│   │   ├── submit.go    # Invoice submission
│   │   ├── outcome.go   # OutcomeUnknownError, FindInvoice
│   │   ├── status.go    # Status polling
│   │   ├── query.go     # Invoice queries
│   │   ├── download.go  # Invoice/UPO download
│   │   └── types.go     # Invoice types
│   ├── fa3/             # FA(3) XML schema
│   │   ├── builder.go   # Invoice builder: the public API
│   │   ├── assemble.go  # Checks the data and builds the Faktura
│   │   ├── amounts.go   # Decimal patterns and the only place that rounds
│   │   ├── rates.go     # VAT rates and their P_13/P_14 fields
│   │   ├── checks.go    # Checks of texts, dates, codes and NIPs
│   │   ├── codes.go     # Currency and country codes of the schema
│   │   ├── errors.go    # ValidationError, FieldError
│   │   ├── types.go     # FA(3) struct definitions, the whole schema
│   │   └── marshal.go   # XML marshaling
│   └── crypto/          # Encryption helpers
│       ├── aes.go       # AES-256-CBC encryption
│       ├── rsa.go       # RSA-OAEP key wrapping
│       └── xades.go     # XAdES signature generation
├── internal/            # Private implementation details
│   ├── httpclient/      # HTTP client with retry logic; knows nothing about KSeF
│   │   ├── client.go    # and does not import pkg/ksef
│   │   └── retry.go     # Decides what is repeated
│   └── kseftest/        # ksef.Client that talks to a local test server
│       └── client.go
├── testdata/            # Test fixtures
│   ├── ksef-openapi.json
│   ├── fa3-schema.xsd
│   ├── xsd/             # Schemas it imports, catalog.xml to find them offline
│   └── sample-invoice-data.go
├── examples/            # Usage examples
│   ├── module_test.go   # Compiles quick start and examples as a separate module
│   ├── basic/           # Simple invoice submission
│   │   └── main.go
│   └── batch/           # Several invoices in one session
│       └── main.go
├── CLAUDE.md            # This file
├── README.md
├── LICENSE              # MIT
├── go.mod
├── go.sum
└── .github/
└── workflows/
└── ci.yml       # GitHub Actions CI

### Code style and conventions

- Follow standard Go conventions (gofumpt, go vet, golint)
- All exported types and functions MUST have godoc comments
- Error handling: return wrapped errors with `fmt.Errorf("operation: %w", err)`
- Context: all operations that make HTTP calls MUST accept `context.Context` as first param
- Naming: use Go conventions — `InvoiceStatus` not `Invoice_Status`, `NIP` not `Nip`
- No panics in library code — always return errors
- Use functional options pattern for client configuration
- Prefer table-driven tests
- Use `t.Helper()` in test helper functions
- Test files go next to the code they test: `submit.go` → `submit_test.go`

### Public API

- Other modules cannot import `internal/`: no internal type in an exported signature.
  `TestSeparateModule_Compiles` in `examples` compiles the quick start of the README and
  the examples like a user does
- Other projects of ours use `fa3`, `crypto` and `Environment.BaseURL`. Do not change
  their exported API without need
- No option may send credentials to another host than those in `environment.go`. Tests
  redirect requests with the transport of `WithHTTPClient`, see `internal/kseftest`

### Repeating requests

- An invoice must never be sent twice by accident. `httpclient` repeats every request
  that surely did not reach KSeF or got a 429, but after other network errors, 408 and
  5xx only GET requests and those with `ksef.Request.Repeatable`
- Set `Repeatable` only if a second request does no harm, and write down why. Requests
  that create something, such as opening a session, are not repeatable
- `SubmitInvoice` returns an `OutcomeUnknownError` unless it is certain that KSeF does
  not have the invoice. If in doubt, the outcome is unknown
- Do not set `http.Request.GetBody` for other requests: `net/http` uses it to repeat them
  on its own. Redirects are only followed for GET

### FA(3) invoices

- `testdata/fa3-schema.xsd` is the authority. `types.go` has the names, order and
  optional elements of the schema; `TestTypes_MatchSchema` compares them
- Never use floats for amounts. Compute with `big.Rat`; only `round` in `amounts.go`
  rounds, half away from zero
- `P_15` is the sum of the printed `P_13` and `P_14` fields. A correction computes both
  states like invoices and subtracts them
- Do not guess tax rules. If the schema does not answer a question, return an error or
  let the caller decide, and say so in the godoc
- `P_16`, `P_17` and `P_18A` are "no" unless the caller sets them. The only rule about
  them: type VAT, PLN, `P_15` above 15000.00 and a line with `Annex15` need `P_18A`. In a
  foreign currency and on corrections the caller decides
- Report every problem as a `FieldError` with the schema path; do not stop at the first
- A new kind of invoice needs a case in `cases_test.go`: it is validated against the XSD
  and, with `KSEF_INTEGRATION=true`, sent to the KSeF test environment. Self-billed
  invoices go to `selfBilledInvoices`: KSeF accepts them only from the buyer, with the
  permission `SelfInvoicing` of the seller
- The tests need `xmllint` (package `libxml2-utils`, part of macOS). Without it they are
  skipped locally, but fail in CI
- `KSEF_INTEGRATION=true go test -run Integration ./...` needs no account: the NIPs are
  made up and the certificates self-signed. It can only reach the test environment. It
  tests the client (`pkg/ksef`), the builder (`pkg/ksef/fa3`) and the quick start of the
  README (`examples`)

### KSeF API details

- **API version:** 2.2.1, see `info.description` in `testdata/ksef-openapi.json`
- **Base URLs:**
  - TEST: `https://api-test.ksef.mf.gov.pl/v2`
  - DEMO: `https://api-demo.ksef.mf.gov.pl/v2`
  - PRODUCTION: `https://api.ksef.mf.gov.pl/v2`
- **OpenAPI spec:** `testdata/ksef-openapi.json`
- **Auth methods:** Token, XAdES certificate
- **Encryption:** AES-256-CBC for invoice payload, RSA-OAEP for symmetric key wrapping
- **Invoice schema:** FA(3) — XML format, XSD at `testdata/fa3-schema.xsd`
- **Rate limits:** per operation, `x-rate-limits` in the OpenAPI spec. `GET /rate-limits`
  returns those that apply; the test environment had lower ones in December 2026
- **Public keys:** one for tokens and one for symmetric keys, `Client.PublicKey`
- **Sessions:** valid for 12 hours, but the access token only for 15 minutes (test
  environment), and the SDK cannot renew it yet. Closing a session without invoices twice
  is refused with the exception 21180, and so is an invoice for a closed session
- **Paging:** `pageOffset` of the invoice query counts pages, not invoices
- **Downloads:** accept JSON as well as XML, or KSeF answers errors with 406 and no reason

### What NOT to do

- Do NOT add any web framework dependencies
- Do NOT add logging libraries — use `log/slog` if logging is needed at all
- Do NOT create a CLI tool in this repo — SDK only
- Do NOT store any real credentials or tokens in code or tests
- Do NOT use `interface{}` or `any` where a concrete type is possible
- Do NOT use init() functions
- Do NOT add build tags unless absolutely necessary
