package crypto

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
)

const testNIP = "5265877635"

// ── helpers ───────────────────────────────────────────────────────────────────

func newRSAKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return key
}

func newECKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}
	return key
}

// certFor returns a PEM-encoded self-signed certificate for key.
func certFor(t *testing.T, key crypto.Signer) []byte {
	t.Helper()
	certPEM, err := selfSignedCertificate(testNIP, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return certPEM
}

func pkcs1PEM(key *rsa.PrivateKey) []byte {
	return pemBlock("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))
}

func pkcs8PEM(t *testing.T, key crypto.Signer) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal PKCS#8 key: %v", err)
	}
	return pemBlock("PRIVATE KEY", der)
}

func sec1PEM(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal SEC 1 key: %v", err)
	}
	return pemBlock("EC PRIVATE KEY", der)
}

func pemBlock(blockType string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
}

// ── LoadCertificateAndKeyFromPEM ──────────────────────────────────────────────

func TestLoadCertificateAndKeyFromPEM_Formats(t *testing.T) {
	rsaKey := newRSAKey(t, 2048)
	p256Key := newECKey(t, elliptic.P256())
	p384Key := newECKey(t, elliptic.P384())

	// "openssl ecparam -genkey" writes the curve OID in front of the key.
	p256OID, err := asn1.Marshal(asn1.ObjectIdentifier{1, 2, 840, 10045, 3, 1, 7})
	if err != nil {
		t.Fatalf("marshal curve OID: %v", err)
	}
	ecParameters := pemBlock("EC PARAMETERS", p256OID)

	cases := []struct {
		name   string
		key    crypto.Signer
		keyPEM []byte
	}{
		{"RSA PKCS#1", rsaKey, pkcs1PEM(rsaKey)},
		{"RSA PKCS#8", rsaKey, pkcs8PEM(t, rsaKey)},
		{"RSA PKCS#1 labeled as PKCS#8", rsaKey, pemBlock("PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsaKey))},
		{"P-256 SEC 1", p256Key, sec1PEM(t, p256Key)},
		{"P-256 SEC 1 after EC PARAMETERS", p256Key, append(ecParameters, sec1PEM(t, p256Key)...)},
		{"P-256 PKCS#8", p256Key, pkcs8PEM(t, p256Key)},
		{"P-384 SEC 1", p384Key, sec1PEM(t, p384Key)},
		{"P-384 PKCS#8", p384Key, pkcs8PEM(t, p384Key)},
		{"key after certificate", p256Key, append(certFor(t, p256Key), pkcs8PEM(t, p256Key)...)},
		{"CRLF line endings", p256Key, bytes.ReplaceAll(sec1PEM(t, p256Key), []byte("\n"), []byte("\r\n"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			certPEM := certFor(t, tc.key)
			cert, key, err := LoadCertificateAndKeyFromPEM(certPEM, tc.keyPEM)
			if err != nil {
				t.Fatalf("LoadCertificateAndKeyFromPEM: %v", err)
			}
			if block, _ := pem.Decode(certPEM); !bytes.Equal(cert.Raw, block.Bytes) {
				t.Error("returned a different certificate")
			}
			if want, ok := tc.key.(interface {
				Equal(x crypto.PrivateKey) bool
			}); !ok || !want.Equal(key) {
				t.Error("returned a different key")
			}
		})
	}
}

func TestLoadCertificateAndKeyFromPEM_CertificateChain(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	leaf := certFor(t, key)
	other := certFor(t, newECKey(t, elliptic.P256()))

	cert, _, err := LoadCertificateAndKeyFromPEM(append(bytes.Clone(leaf), other...), pkcs8PEM(t, key))
	if err != nil {
		t.Fatalf("LoadCertificateAndKeyFromPEM: %v", err)
	}
	if block, _ := pem.Decode(leaf); !bytes.Equal(cert.Raw, block.Bytes) {
		t.Error("did not return the first certificate")
	}
}

func TestLoadCertificateAndKeyFromPEM_Errors(t *testing.T) {
	rsaKey := newRSAKey(t, 2048)
	ecKey := newECKey(t, elliptic.P256())
	otherECKey := newECKey(t, elliptic.P256())
	rsa1024 := newRSAKey(t, 1024)
	p224 := newECKey(t, elliptic.P224())
	p521 := newECKey(t, elliptic.P521())
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 key: %v", err)
	}
	legacyEncrypted := pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY",
		Headers: map[string]string{
			"Proc-Type": "4,ENCRYPTED",
			"DEK-Info":  "AES-256-CBC,00112233445566778899AABBCCDDEEFF",
		},
		Bytes: []byte("ciphertext"),
	})
	encrypted := pemBlock("ENCRYPTED PRIVATE KEY", []byte("ciphertext"))
	garbageCert := pemBlock("CERTIFICATE", []byte("garbage"))

	cases := []struct {
		name    string
		certPEM []byte
		keyPEM  []byte
		want    error  // sentinel, if there is one
		message string // expected part of the message
	}{
		{"PKCS#8 encrypted key", certFor(t, rsaKey), encrypted, ErrEncryptedPrivateKey, "password"},
		{"legacy encrypted key", certFor(t, rsaKey), legacyEncrypted, ErrEncryptedPrivateKey, "password"},
		{"other RSA key", certFor(t, rsaKey), pkcs1PEM(newRSAKey(t, 2048)), ErrKeyMismatch, "does not belong"},
		{"other EC key", certFor(t, ecKey), sec1PEM(t, otherECKey), ErrKeyMismatch, "does not belong"},
		{"key of another type", certFor(t, ecKey), pkcs1PEM(rsaKey), ErrKeyMismatch, "does not belong"},
		{"RSA 1024", certFor(t, rsa1024), pkcs1PEM(rsa1024), ErrUnsupportedKey, "1024"},
		{"P-224", certFor(t, p224), sec1PEM(t, p224), ErrUnsupportedKey, "P-224"},
		{"P-521", certFor(t, p521), sec1PEM(t, p521), ErrUnsupportedKey, "P-521"},
		{"EdDSA", certFor(t, ed25519Key), pkcs8PEM(t, ed25519Key), ErrUnsupportedKey, "RSA"},
		{"empty certificate", nil, pkcs1PEM(rsaKey), nil, "no certificate"},
		{"garbage certificate", []byte("garbage"), pkcs1PEM(rsaKey), nil, "no certificate"},
		{"garbage in certificate block", garbageCert, pkcs1PEM(rsaKey), nil, "parse certificate"},
		{"key instead of certificate", pkcs1PEM(rsaKey), pkcs1PEM(rsaKey), nil, "no certificate"},
		{"empty key", certFor(t, rsaKey), nil, nil, "no private key"},
		{"garbage key", certFor(t, rsaKey), []byte("garbage"), nil, "no private key"},
		{"garbage in key block", certFor(t, rsaKey), pemBlock("PRIVATE KEY", []byte("garbage")), nil, "private key"},
		{"certificate instead of key", certFor(t, rsaKey), certFor(t, rsaKey), nil, "no private key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cert, key, err := LoadCertificateAndKeyFromPEM(tc.certPEM, tc.keyPEM)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if cert != nil || key != nil {
				t.Error("returned a certificate or key together with an error")
			}
			for _, sentinel := range []error{ErrEncryptedPrivateKey, ErrKeyMismatch, ErrUnsupportedKey} {
				if got, want := errors.Is(err, sentinel), errors.Is(tc.want, sentinel); got != want {
					t.Errorf("errors.Is(%q, %q) = %v, want %v", err, sentinel, got, want)
				}
			}
			if !strings.Contains(err.Error(), tc.message) {
				t.Errorf("error = %q, want it to contain %q", err, tc.message)
			}
		})
	}
}

// TestLoadCertificateAndKeyFromPEM_ErrorsRevealNothing damages a key in several
// ways. The error must be the same for all of them: the errors of crypto/x509
// and encoding/asn1 describe the bytes they stumbled over.
func TestLoadCertificateAndKeyFromPEM_ErrorsRevealNothing(t *testing.T) {
	key := newECKey(t, elliptic.P256())
	certPEM := certFor(t, key)
	valid, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	damage := func(offset int) []byte {
		der := bytes.Clone(valid)
		der[offset] ^= 0xFF
		return pemBlock("PRIVATE KEY", der)
	}

	want := ""
	for name, keyPEM := range map[string][]byte{
		"first tag":       damage(0),
		"version tag":     damage(3),
		"algorithm tag":   damage(6),
		"truncated":       pemBlock("PRIVATE KEY", valid[:len(valid)/2]),
		"without header":  pemBlock("PRIVATE KEY", valid[len(valid)/2:]),
		"secret in label": pemBlock("SECRET PRIVATE KEY", valid[1:]),
	} {
		_, _, err := LoadCertificateAndKeyFromPEM(certPEM, keyPEM)
		if err == nil {
			t.Fatalf("%s: expected error, got nil", name)
		}
		if want == "" {
			want = err.Error()
		}
		if err.Error() != want {
			t.Errorf("%s: error depends on the key: %q, want %q", name, err, want)
		}
	}
}
