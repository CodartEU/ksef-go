package crypto

import (
	"bytes"
	"crypto"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"regexp"
	"strings"
	"testing"
)

// ── GenerateTestCertificate ───────────────────────────────────────────────────

func TestGenerateTestCertificate_ReturnsPEMBlocks(t *testing.T) {
	certPEM, keyPEM, err := GenerateTestCertificate("5265877635")
	if err != nil {
		t.Fatalf("GenerateTestCertificate: %v", err)
	}
	if certPEM == nil {
		t.Fatal("certPEM is nil")
	}
	if keyPEM == nil {
		t.Fatal("keyPEM is nil")
	}

	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		t.Fatalf("certPEM: expected CERTIFICATE block, got %v", certBlock)
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || keyBlock.Type != "RSA PRIVATE KEY" {
		t.Fatalf("keyPEM: expected RSA PRIVATE KEY block, got %v", keyBlock)
	}
}

// generators lists the functions that create test certificates.
var generators = []struct {
	name     string
	generate func(nip string) (certPEM, keyPEM []byte, err error)
}{
	{"RSA", GenerateTestCertificate},
	{"EC", GenerateTestCertificateEC},
}

// TestGenerateTestCertificate_Subject checks the attributes that KSeF requires in
// the certificate of a natural person.
func TestGenerateTestCertificate_Subject(t *testing.T) {
	const nip = "5265877635"
	for _, tc := range generators {
		t.Run(tc.name, func(t *testing.T) {
			certPEM, _, err := tc.generate(nip)
			if err != nil {
				t.Fatalf("generate certificate: %v", err)
			}
			block, _ := pem.Decode(certPEM)
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				t.Fatalf("parse certificate: %v", err)
			}

			got := make(map[string][]any)
			for _, attr := range cert.Subject.Names {
				got[attr.Type.String()] = append(got[attr.Type.String()], attr.Value)
			}
			for _, want := range []struct{ name, oid, value string }{
				{"givenName", "2.5.4.42", "Jan"},
				{"surname", "2.5.4.4", "Testowy"},
				{"serialNumber", "2.5.4.5", "TINPL-" + nip},
				{"commonName", "2.5.4.3", nip},
				{"countryName", "2.5.4.6", "PL"},
			} {
				if values := got[want.oid]; len(values) != 1 || values[0] != want.value {
					t.Errorf("%s = %v, want [%s]", want.name, values, want.value)
				}
			}
		})
	}
}

func TestGenerateTestCertificateEC_KeyPairConsistent(t *testing.T) {
	certPEM, keyPEM, err := GenerateTestCertificateEC("1234567890")
	if err != nil {
		t.Fatalf("GenerateTestCertificateEC: %v", err)
	}

	certBlock, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		t.Errorf("certificate is not self-signed: %v", err)
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || keyBlock.Type != "EC PRIVATE KEY" {
		t.Fatal("keyPEM: expected EC PRIVATE KEY block")
	}
	privateKey, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	if privateKey.Curve != elliptic.P256() {
		t.Errorf("curve = %s, want P-256", privateKey.Curve.Params().Name)
	}
	if !privateKey.PublicKey.Equal(cert.PublicKey) {
		t.Error("certificate public key does not match private key")
	}
}

func TestGenerateTestCertificate_RSAKeyPairConsistent(t *testing.T) {
	certPEM, keyPEM, err := GenerateTestCertificate("1234567890")
	if err != nil {
		t.Fatalf("GenerateTestCertificate: %v", err)
	}

	certBlock, _ := pem.Decode(certPEM)
	cert, _ := x509.ParseCertificate(certBlock.Bytes)

	keyBlock, _ := pem.Decode(keyPEM)
	privateKey, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}

	// Verify the public key in the cert matches the private key.
	certPub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		t.Fatal("certificate public key is not RSA")
	}
	if certPub.N.Cmp(privateKey.PublicKey.N) != 0 {
		t.Error("certificate public key does not match private key")
	}
}

// ── SignXML ───────────────────────────────────────────────────────────────────

// testFixture builds a cert+key pair once and reuses them across subtests.
type testFixture struct {
	cert       *x509.Certificate
	privateKey *rsa.PrivateKey
}

func newTestFixture(t *testing.T) *testFixture {
	t.Helper()
	certPEM, keyPEM, err := GenerateTestCertificate("5265877635")
	if err != nil {
		t.Fatalf("GenerateTestCertificate: %v", err)
	}
	certBlock, _ := pem.Decode(certPEM)
	cert, _ := x509.ParseCertificate(certBlock.Bytes)
	keyBlock, _ := pem.Decode(keyPEM)
	privateKey, _ := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
	return &testFixture{cert: cert, privateKey: privateKey}
}

// sampleDoc builds a canonical-form AuthTokenRequest (no XML declaration,
// no extra whitespace) matching the format expected by SignXML.
func sampleDoc(challenge, nip string) []byte {
	return []byte(
		`<AuthTokenRequest xmlns="http://ksef.mf.gov.pl/auth/token/2.0"` +
			` xmlns:xsd="http://www.w3.org/2001/XMLSchema"` +
			` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
			`<Challenge>` + challenge + `</Challenge>` +
			`<ContextIdentifier><Nip>` + nip + `</Nip></ContextIdentifier>` +
			`<SubjectIdentifierType>certificateSubject</SubjectIdentifierType>` +
			`</AuthTokenRequest>`,
	)
}

func TestSignXML_ReturnsXMLDeclaration(t *testing.T) {
	f := newTestFixture(t)
	doc := sampleDoc("20250625-CR-TESTCHALLENGE-46", "5265877635")

	signed, err := SignXML(doc, f.cert, f.privateKey)
	if err != nil {
		t.Fatalf("SignXML: %v", err)
	}
	if !bytes.HasPrefix(signed, []byte(`<?xml version="1.0" encoding="utf-8"?>`)) {
		t.Errorf("signed doc does not start with XML declaration, got: %.60s", signed)
	}
}

func TestSignXML_ContainsExpectedStructure(t *testing.T) {
	f := newTestFixture(t)
	doc := sampleDoc("CHALLENGE-001", "5265877635")

	signed, err := SignXML(doc, f.cert, f.privateKey)
	if err != nil {
		t.Fatalf("SignXML: %v", err)
	}
	s := string(signed)

	want := []string{
		`<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#"`,
		`<ds:SignedInfo`,
		`<ds:CanonicalizationMethod Algorithm="http://www.w3.org/TR/2001/REC-xml-c14n-20010315"`,
		`<ds:SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"`,
		`<ds:Reference Id="Reference-0" URI="">`,
		`Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"`,
		`<ds:DigestValue>`,
		`<ds:SignatureValue`,
		`<ds:X509Certificate>`,
		`<xades:QualifyingProperties`,
		`<xades:SignedProperties`,
		`<xades:SigningTime>`,
		`<xades:SigningCertificateV2>`,
		`</AuthTokenRequest>`,
	}
	for _, fragment := range want {
		if !strings.Contains(s, fragment) {
			t.Errorf("signed doc missing expected fragment: %s", fragment)
		}
	}
}

func TestSignXML_OriginalContentPreserved(t *testing.T) {
	const challenge = "20250625-CR-20F5EE4000-DA48AE4124-46"
	const nip = "5265877635"
	f := newTestFixture(t)
	doc := sampleDoc(challenge, nip)

	signed, err := SignXML(doc, f.cert, f.privateKey)
	if err != nil {
		t.Fatalf("SignXML: %v", err)
	}
	s := string(signed)

	if !strings.Contains(s, "<Challenge>"+challenge+"</Challenge>") {
		t.Error("Challenge element not present in signed document")
	}
	if !strings.Contains(s, "<Nip>"+nip+"</Nip>") {
		t.Error("Nip element not present in signed document")
	}
	if !strings.Contains(s, "<SubjectIdentifierType>certificateSubject</SubjectIdentifierType>") {
		t.Error("SubjectIdentifierType not present in signed document")
	}
}

// signedDocTemplate is the complete signed document for
// sampleDoc("CHALLENGE", "5265877635") with the values that differ between runs
// replaced by placeholders. KSeF accepts this structure; only SIGNATURE_METHOD
// may depend on the key type.
const signedDocTemplate = `<?xml version="1.0" encoding="utf-8"?>` +
	`<AuthTokenRequest xmlns="http://ksef.mf.gov.pl/auth/token/2.0"` +
	` xmlns:xsd="http://www.w3.org/2001/XMLSchema"` +
	` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
	`<Challenge>CHALLENGE</Challenge>` +
	`<ContextIdentifier><Nip>5265877635</Nip></ContextIdentifier>` +
	`<SubjectIdentifierType>certificateSubject</SubjectIdentifierType>` +
	`<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#" Id="Signature-ID">` +
	`<ds:SignedInfo xmlns="http://ksef.mf.gov.pl/auth/token/2.0"` +
	` xmlns:ds="http://www.w3.org/2000/09/xmldsig#"` +
	` xmlns:xsd="http://www.w3.org/2001/XMLSchema"` +
	` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
	`<ds:CanonicalizationMethod Algorithm="http://www.w3.org/TR/2001/REC-xml-c14n-20010315">` +
	`</ds:CanonicalizationMethod>` +
	`<ds:SignatureMethod Algorithm="SIGNATURE_METHOD"></ds:SignatureMethod>` +
	`<ds:Reference Id="Reference-0" URI="">` +
	`<ds:Transforms>` +
	`<ds:Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"></ds:Transform>` +
	`<ds:Transform Algorithm="http://www.w3.org/TR/2001/REC-xml-c14n-20010315"></ds:Transform>` +
	`</ds:Transforms>` +
	`<ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"></ds:DigestMethod>` +
	`<ds:DigestValue>BASE64</ds:DigestValue>` +
	`</ds:Reference>` +
	`<ds:Reference Type="http://uri.etsi.org/01903#SignedProperties" URI="#SignedProperties-ID">` +
	`<ds:Transforms>` +
	`<ds:Transform Algorithm="http://www.w3.org/TR/2001/REC-xml-c14n-20010315"></ds:Transform>` +
	`</ds:Transforms>` +
	`<ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"></ds:DigestMethod>` +
	`<ds:DigestValue>BASE64</ds:DigestValue>` +
	`</ds:Reference>` +
	`</ds:SignedInfo>` +
	`<ds:SignatureValue Id="SignatureValue-ID">BASE64</ds:SignatureValue>` +
	`<ds:KeyInfo Id="KeyInfo-ID"><ds:X509Data>` +
	`<ds:X509Certificate>BASE64</ds:X509Certificate>` +
	`</ds:X509Data></ds:KeyInfo>` +
	`<ds:Object Id="Object-ID">` +
	`<xades:QualifyingProperties xmlns:xades="http://uri.etsi.org/01903/v1.3.2#" Target="#Signature-ID">` +
	`<xades:SignedProperties xmlns="http://ksef.mf.gov.pl/auth/token/2.0"` +
	` xmlns:ds="http://www.w3.org/2000/09/xmldsig#"` +
	` xmlns:xades="http://uri.etsi.org/01903/v1.3.2#"` +
	` xmlns:xsd="http://www.w3.org/2001/XMLSchema"` +
	` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" Id="SignedProperties-ID">` +
	`<xades:SignedSignatureProperties>` +
	`<xades:SigningTime>TIME</xades:SigningTime>` +
	`<xades:SigningCertificateV2><xades:Cert><xades:CertDigest>` +
	`<ds:DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"></ds:DigestMethod>` +
	`<ds:DigestValue>BASE64</ds:DigestValue>` +
	`</xades:CertDigest></xades:Cert></xades:SigningCertificateV2>` +
	`</xades:SignedSignatureProperties>` +
	`</xades:SignedProperties>` +
	`</xades:QualifyingProperties>` +
	`</ds:Object>` +
	`</ds:Signature>` +
	`</AuthTokenRequest>`

func TestSignXML_DocumentStructure(t *testing.T) {
	f := newTestFixture(t)

	signed, err := SignXML(sampleDoc("CHALLENGE", "5265877635"), f.cert, f.privateKey)
	if err != nil {
		t.Fatalf("SignXML: %v", err)
	}

	want := strings.Replace(signedDocTemplate, "SIGNATURE_METHOD",
		"http://www.w3.org/2001/04/xmldsig-more#rsa-sha256", 1)
	if got := maskVariableParts(signed); got != want {
		t.Errorf("document structure changed\n got: %s\nwant: %s", got, want)
	}
}

func TestSignXML_SignatureVerifies(t *testing.T) {
	f := newTestFixture(t)
	doc := sampleDoc("20250625-CR-VERIFY-TEST", "5265877635")

	signed, err := SignXML(doc, f.cert, f.privateKey)
	if err != nil {
		t.Fatalf("SignXML: %v", err)
	}
	verifySignedDoc(t, signed, doc)
}

func TestSignXML_ErrorOnMissingClosingTag(t *testing.T) {
	f := newTestFixture(t)
	malformed := []byte(`<AuthTokenRequest><Challenge>x</Challenge>`) // no closing tag
	_, err := SignXML(malformed, f.cert, f.privateKey)
	if err == nil {
		t.Fatal("expected error for missing closing tag, got nil")
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

// extractElement returns the substring of haystack from the first occurrence
// of openTag (inclusive) to the end of closeTag (inclusive).
func extractElement(t *testing.T, haystack []byte, openTag, closeTag string) string {
	t.Helper()
	s := string(haystack)
	start := strings.Index(s, openTag)
	if start < 0 {
		t.Fatalf("extractElement: openTag %q not found", openTag)
	}
	end := strings.Index(s[start:], closeTag)
	if end < 0 {
		t.Fatalf("extractElement: closeTag %q not found after openTag", closeTag)
	}
	return s[start : start+end+len(closeTag)]
}

// maskVariableParts replaces everything that differs between two signatures
// made with the same key type by the placeholders used in signedDocTemplate.
func maskVariableParts(signed []byte) string {
	s := regexp.MustCompile(`(Signature|Value|Info|Object|Properties)-[0-9A-F]{8}"`).
		ReplaceAllString(string(signed), `$1-ID"`)
	s = regexp.MustCompile(`>[0-9A-Za-z+/]{40,}=*<`).ReplaceAllString(s, `>BASE64<`)
	return regexp.MustCompile(`>\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ<`).ReplaceAllString(s, `>TIME<`)
}

// verifySignedDoc does what the recipient of a signed document does: it
// recomputes the digests of both references and of the certificate, and verifies
// the signature with the public key of the embedded certificate.
//
// SignXML embeds ds:SignedInfo and xades:SignedProperties in canonical form, so
// their bytes can be hashed as they are.
func verifySignedDoc(t *testing.T, signed, original []byte) {
	t.Helper()

	signature := extractElement(t, signed, "<ds:Signature ", "</ds:Signature>")
	unsigned := strings.Replace(string(signed), signature, "", 1)
	unsigned = strings.TrimPrefix(unsigned, `<?xml version="1.0" encoding="utf-8"?>`)
	if unsigned != string(original) {
		t.Errorf("document without signature = %s, want %s", unsigned, original)
	}

	signedInfo := extractElement(t, signed, "<ds:SignedInfo", "</ds:SignedInfo>")
	signedProps := extractElement(t, signed, "<xades:SignedProperties", "</xades:SignedProperties>")
	docRef := extractElement(t, []byte(signedInfo), "<ds:Reference Id=", "</ds:Reference>")
	propsRef := extractElement(t, []byte(signedInfo), "<ds:Reference Type=", "</ds:Reference>")
	certDER := decodeElement(t, signed, "ds:X509Certificate")

	id := regexp.MustCompile(` URI="#(SignedProperties-[^"]+)"`).FindStringSubmatch(propsRef)
	if id == nil || !strings.Contains(signedProps, ` Id="`+id[1]+`">`) {
		t.Errorf("reference %s does not point to %s", propsRef, signedProps)
	}

	for _, digest := range []struct {
		name    string
		element string
		data    []byte
	}{
		{"document", docRef, []byte(unsigned)},
		{"SignedProperties", propsRef, []byte(signedProps)},
		{"certificate", signedProps, certDER},
	} {
		want := sha256.Sum256(digest.data)
		if got := decodeElement(t, []byte(digest.element), "ds:DigestValue"); !bytes.Equal(got, want[:]) {
			t.Errorf("%s digest = %x, want %x", digest.name, got, want)
		}
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatalf("parse embedded certificate: %v", err)
	}
	digest := sha256.Sum256([]byte(signedInfo))
	sigValue := decodeElement(t, signed, "ds:SignatureValue")

	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		if !strings.Contains(signedInfo, `<ds:SignatureMethod Algorithm="`+AlgRSASHA256+`">`) {
			t.Error("SignatureMethod is not rsa-sha256")
		}
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sigValue); err != nil {
			t.Errorf("RSA signature verification failed: %v", err)
		}
	default:
		t.Fatalf("unexpected public key type %T", pub)
	}
}

// decodeElement returns the base64-decoded content of the first element with the
// given qualified name.
func decodeElement(t *testing.T, haystack []byte, name string) []byte {
	t.Helper()
	element := extractElement(t, haystack, "<"+name, "</"+name+">")
	content := strings.TrimSuffix(element[strings.Index(element, ">")+1:], "</"+name+">")
	decoded, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		t.Fatalf("base64 decode %s: %v", name, err)
	}
	return decoded
}
