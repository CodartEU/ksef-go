// Package auth provides authentication mechanisms for the KSeF API.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/CodartEU/ksef-go/pkg/ksef"
)

// TokenAuthenticator authenticates with the KSeF API using a KSeF token.
//
// The authentication flow is:
//  1. POST /auth/challenge — obtain a one-time challenge and timestamp.
//  2. POST /auth/ksef-token — submit the token encrypted with the KSeF public
//     key (RSA-OAEP / SHA-256, format: "token|timestampMs").
//  3. GET  /auth/{referenceNumber} — poll until status 200 (success).
//  4. POST /auth/token/redeem — exchange the operation token for access and
//     refresh tokens.
type TokenAuthenticator struct {
	login

	publicKey *rsa.PublicKey
}

// NewTokenAuthenticator creates a TokenAuthenticator.
//
// publicKey encrypts the token. Get it from [ksef.Client.PublicKey] with
// [ksef.KeyUsageToken]; KSeF has another key for the keys of sessions.
func NewTokenAuthenticator(client *ksef.Client, publicKey *rsa.PublicKey) *TokenAuthenticator {
	return &TokenAuthenticator{login: newLogin(client), publicKey: publicKey}
}

// Authenticate executes the full KSeF token authentication flow and returns
// the resulting tokens on success.
//
// nip is the Polish tax identifier (NIP) of the entity being authenticated.
// token is the KSeF-issued API token secret.
func (a *TokenAuthenticator) Authenticate(ctx context.Context, nip, token string) (*AuthResult, error) {
	ch, err := a.getChallenge(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth/token: %w", err)
	}
	encToken, err := encryptToken(a.publicKey, token, ch.TimestampMs)
	if err != nil {
		return nil, fmt.Errorf("auth/token: encrypt token: %w", err)
	}
	body, err := json.Marshal(initTokenRequest{
		Challenge:         ch.Challenge,
		ContextIdentifier: contextIdentifier{Type: "Nip", Value: nip},
		EncryptedToken:    encToken,
	})
	if err != nil {
		return nil, fmt.Errorf("auth/token: encode request: %w", err)
	}

	operation, err := a.submit(ctx, "/auth/ksef-token", "application/json", body)
	if err != nil {
		return nil, fmt.Errorf("auth/token: submit token: %w", err)
	}
	result, err := a.finish(ctx, operation)
	if err != nil {
		return nil, fmt.Errorf("auth/token: %w", err)
	}
	return result, nil
}

// ── private helpers ───────────────────────────────────────────────────────────

// initTokenRequest mirrors the POST /auth/ksef-token request body.
type initTokenRequest struct {
	Challenge         string            `json:"challenge"`
	ContextIdentifier contextIdentifier `json:"contextIdentifier"`
	EncryptedToken    string            `json:"encryptedToken"`
}

// contextIdentifier identifies the entity context for an auth request.
type contextIdentifier struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// encryptToken encrypts the token payload using RSA-OAEP with SHA-256.
// The plaintext format is "token|timestampMs" as required by the KSeF API.
// The result is Base64 (standard encoding) encoded.
func encryptToken(pub *rsa.PublicKey, token string, timestampMs int64) (string, error) {
	plaintext := fmt.Sprintf("%s|%d", token, timestampMs)
	ciphertext, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, []byte(plaintext), nil)
	if err != nil {
		return "", fmt.Errorf("RSA-OAEP encrypt: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}
