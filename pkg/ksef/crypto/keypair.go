package crypto

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// minRSABits is the smallest RSA key that KSeF accepts.
const minRSABits = 2048

// Reasons why a certificate and its private key cannot be used for signing.
// Inspect errors with [errors.Is].
var (
	// ErrEncryptedPrivateKey means that the private key is protected with a
	// password. It has to be decrypted before it is passed to this package.
	ErrEncryptedPrivateKey = errors.New("private key is password-protected")

	// ErrUnsupportedKey means that KSeF does not accept signatures made with a
	// key of this type or size.
	ErrUnsupportedKey = errors.New("unsupported key")

	// ErrKeyMismatch means that the private key does not belong to the
	// certificate.
	ErrKeyMismatch = errors.New("private key does not belong to the certificate")
)

// LoadCertificateAndKeyFromPEM parses a PEM-encoded X.509 certificate and its
// private key, and checks that they belong together and can be used with
// [SignXML]. It does not check the validity period of the certificate.
//
// If certPEM holds a chain, the first certificate is used. The key may have one
// of these formats:
//   - "BEGIN PRIVATE KEY"     — PKCS#8, RSA or EC.
//   - "BEGIN RSA PRIVATE KEY" — PKCS#1.
//   - "BEGIN EC PRIVATE KEY"  — SEC 1, also after an "EC PARAMETERS" block.
//
// The error wraps [ErrEncryptedPrivateKey], [ErrUnsupportedKey] or
// [ErrKeyMismatch] where one of them applies. It never contains key material.
func LoadCertificateAndKeyFromPEM(certPEM, keyPEM []byte) (*x509.Certificate, crypto.Signer, error) {
	cert, err := parseCertificatePEM(certPEM)
	if err != nil {
		return nil, nil, fmt.Errorf("crypto: %w", err)
	}
	if _, err = signatureMethod(cert); err != nil {
		return nil, nil, fmt.Errorf("crypto: %w", err)
	}

	key, err := parsePrivateKeyPEM(keyPEM)
	if err != nil {
		return nil, nil, fmt.Errorf("crypto: %w", err)
	}
	if err := checkKeyBelongsTo(cert, key); err != nil {
		return nil, nil, fmt.Errorf("crypto: %w", err)
	}
	return cert, key, nil
}

// parseCertificatePEM returns the first certificate in data.
func parseCertificatePEM(data []byte) (*x509.Certificate, error) {
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse certificate: %w", err)
		}
		return cert, nil
	}
	return nil, errors.New("no certificate found in PEM data")
}

// parsePrivateKeyPEM returns the first private key in data. Blocks of other
// types, such as EC PARAMETERS, are skipped.
func parsePrivateKeyPEM(data []byte) (crypto.Signer, error) {
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if !strings.HasSuffix(block.Type, "PRIVATE KEY") {
			continue
		}
		// PKCS#8 has its own block type for encrypted keys. The older formats
		// use the headers of RFC 1421: "Proc-Type: 4,ENCRYPTED".
		if block.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED") {
			return nil, ErrEncryptedPrivateKey
		}
		return parsePrivateKeyDER(block.Bytes)
	}
	return nil, errors.New("no private key found in PEM data")
}

// parsePrivateKeyDER tries all formats, because the PEM block type is not always
// right.
//
// The errors of crypto/x509 describe the bytes that could not be parsed, so they
// are not passed on.
func parsePrivateKeyDER(der []byte) (crypto.Signer, error) {
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParseECPrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if signer, ok := key.(crypto.Signer); ok {
			return signer, nil
		}
	}
	return nil, errors.New("private key is damaged or not an RSA or EC key in PKCS#1, PKCS#8 or SEC 1 format")
}

// signatureMethod returns the XML Signature algorithm for the key of cert, or
// ErrUnsupportedKey if KSeF does not accept such keys.
func signatureMethod(cert *x509.Certificate) (string, error) {
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		if bits := pub.N.BitLen(); bits < minRSABits {
			return "", fmt.Errorf("%w: RSA key has %d bits, need at least %d", ErrUnsupportedKey, bits, minRSABits)
		}
		return AlgRSASHA256, nil
	case *ecdsa.PublicKey:
		if pub.Curve != elliptic.P256() && pub.Curve != elliptic.P384() {
			curve := pub.Curve.Params().Name
			return "", fmt.Errorf("%w: elliptic curve %s, need P-256 or P-384", ErrUnsupportedKey, curve)
		}
		return AlgECDSASHA256, nil
	default:
		return "", fmt.Errorf("%w: need an RSA or EC key", ErrUnsupportedKey)
	}
}

// checkKeyBelongsTo returns ErrKeyMismatch unless key is the private key of cert.
func checkKeyBelongsTo(cert *x509.Certificate, key crypto.Signer) error {
	pub, ok := cert.PublicKey.(interface{ Equal(x crypto.PublicKey) bool })
	if !ok || !pub.Equal(key.Public()) {
		return ErrKeyMismatch
	}
	return nil
}
