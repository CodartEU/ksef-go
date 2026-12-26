package auth

import (
	"bytes"
	"context"
	"crypto"
	"crypto/x509"
	"fmt"

	"github.com/CodartEU/ksef-go/pkg/ksef"
	ksefcrypto "github.com/CodartEU/ksef-go/pkg/ksef/crypto"
)

// XAdESAuthenticator authenticates with the KSeF API using an XAdES-BES
// electronic signature over an AuthTokenRequest XML document.
//
// The authentication flow is:
//  1. POST /auth/challenge — obtain a one-time challenge and timestamp.
//  2. Build and sign the AuthTokenRequest XML with XAdES-BES.
//  3. POST /auth/xades-signature — submit the signed XML document.
//  4. GET  /auth/{referenceNumber} — poll until status 200 (success).
//  5. POST /auth/token/redeem — exchange the operation token for access and
//     refresh tokens.
type XAdESAuthenticator struct {
	login
}

// NewXAdESAuthenticator creates an XAdESAuthenticator.
func NewXAdESAuthenticator(client *ksef.Client) *XAdESAuthenticator {
	return &XAdESAuthenticator{login: newLogin(client)}
}

// Authenticate executes the full KSeF XAdES authentication flow and returns
// the resulting tokens on success.
//
// nip is the Polish tax identifier (NIP) of the entity being authenticated.
// certPEM is the PEM-encoded X.509 certificate to use for signing.
// keyPEM is the PEM-encoded private key of that certificate: RSA with at least
// 2048 bits, or EC P-256 or P-384. See [ksefcrypto.LoadCertificateAndKeyFromPEM]
// for the accepted formats and for the errors that an unusable key causes.
func (a *XAdESAuthenticator) Authenticate(ctx context.Context, nip string, certPEM, keyPEM []byte) (*AuthResult, error) {
	cert, privateKey, err := ksefcrypto.LoadCertificateAndKeyFromPEM(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("auth/xades: parse credentials: %w", err)
	}

	ch, err := a.getChallenge(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth/xades: %w", err)
	}
	signedXML, err := buildAndSign(ch.Challenge, nip, cert, privateKey)
	if err != nil {
		return nil, fmt.Errorf("auth/xades: build signed XML: %w", err)
	}

	operation, err := a.submit(ctx, "/auth/xades-signature", "application/xml", signedXML)
	if err != nil {
		return nil, fmt.Errorf("auth/xades: submit signature: %w", err)
	}
	result, err := a.finish(ctx, operation)
	if err != nil {
		return nil, fmt.Errorf("auth/xades: %w", err)
	}
	return result, nil
}

// ── private helpers ───────────────────────────────────────────────────────────

// buildAndSign constructs the canonical AuthTokenRequest document and applies
// an enveloped XAdES-BES signature.
//
// The canonical document form (no XML declaration, compact, namespace
// declarations in C14N 1.0 alphabetical order) is required so that the
// document digest matches what a verifier computes after applying the
// enveloped-signature transform and C14N.
func buildAndSign(challenge, nip string, cert *x509.Certificate, key crypto.Signer) ([]byte, error) {
	doc := buildAuthRequestDoc(challenge, nip)
	return ksefcrypto.SignXML(doc, cert, key)
}

// buildAuthRequestDoc returns the canonical-form AuthTokenRequest element
// (no XML declaration, compact, namespaces in C14N sorted order).
//
// challenge and nip are escaped for XML safety.
func buildAuthRequestDoc(challenge, nip string) []byte {
	var buf bytes.Buffer
	buf.WriteString(`<AuthTokenRequest`)
	buf.WriteString(` xmlns="` + ksefcrypto.NSKSeFAuth + `"`)
	buf.WriteString(` xmlns:xsd="http://www.w3.org/2001/XMLSchema"`)
	buf.WriteString(` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	buf.WriteString(`<Challenge>`)
	xmlEscapeText(&buf, challenge)
	buf.WriteString(`</Challenge>`)
	buf.WriteString(`<ContextIdentifier><Nip>`)
	xmlEscapeText(&buf, nip)
	buf.WriteString(`</Nip></ContextIdentifier>`)
	buf.WriteString(`<SubjectIdentifierType>certificateSubject</SubjectIdentifierType>`)
	buf.WriteString(`</AuthTokenRequest>`)
	return buf.Bytes()
}

// xmlEscapeText writes s to w with XML special characters escaped.
func xmlEscapeText(w *bytes.Buffer, s string) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			w.WriteString("&amp;")
		case '<':
			w.WriteString("&lt;")
		case '>':
			w.WriteString("&gt;")
		default:
			w.WriteByte(s[i])
		}
	}
}
