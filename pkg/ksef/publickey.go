package ksef

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// KeyUsage says what a public key of KSeF encrypts. KSeF has a different key for
// each usage and refuses data that is encrypted with the wrong one.
type KeyUsage string

const (
	// KeyUsageToken is for the KSeF token of a login, see package auth.
	KeyUsageToken KeyUsage = "KsefTokenEncryption" //nolint:gosec // not a credential
	// KeyUsageSymmetricKey is for the AES key of a session, see package session.
	KeyUsageSymmetricKey KeyUsage = "SymmetricKeyEncryption"
)

// publicKeyCertificate mirrors an entry of the GET
// /security/public-key-certificates response body.
type publicKeyCertificate struct {
	Certificate []byte     `json:"certificate"` // DER
	ValidFrom   time.Time  `json:"validFrom"`
	ValidTo     time.Time  `json:"validTo"`
	Usage       []KeyUsage `json:"usage"`
}

// PublicKey asks KSeF for the RSA key that is currently valid for usage. If there
// are several, it returns the newest.
//
// KSeF replaces its keys from time to time, so do not store them for long.
func (c *Client) PublicKey(ctx context.Context, usage KeyUsage) (*rsa.PublicKey, error) {
	body, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/security/public-key-certificates"})
	if err != nil {
		return nil, fmt.Errorf("public key: %w", err)
	}
	var certificates []publicKeyCertificate
	if err := json.Unmarshal(body, &certificates); err != nil {
		return nil, fmt.Errorf("ksef: public key: decode response: %w", err)
	}

	slices.SortStableFunc(certificates, func(a, b publicKeyCertificate) int {
		return b.ValidFrom.Compare(a.ValidFrom)
	})
	now := time.Now()
	for _, certificate := range certificates {
		if !slices.Contains(certificate.Usage, usage) ||
			now.Before(certificate.ValidFrom) || now.After(certificate.ValidTo) {
			continue
		}
		parsed, err := x509.ParseCertificate(certificate.Certificate)
		if err != nil {
			return nil, fmt.Errorf("ksef: public key: parse certificate: %w", err)
		}
		if key, ok := parsed.PublicKey.(*rsa.PublicKey); ok {
			return key, nil
		}
	}
	return nil, fmt.Errorf("ksef: public key: KSeF has no valid RSA key for %s", usage)
}
