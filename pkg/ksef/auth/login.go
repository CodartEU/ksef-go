package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef"
)

// AuthResult holds the tokens returned after a successful KSeF authentication.
type AuthResult struct { //nolint:revive // renaming it would break callers for no gain
	// AccessToken is the JWT access token used to authorize API calls.
	AccessToken string
	// AccessTokenValidUntil is the expiry time of AccessToken.
	AccessTokenValidUntil time.Time
	// RefreshToken is the JWT token used to obtain a new AccessToken without
	// re-authenticating from scratch.
	RefreshToken string
	// RefreshTokenValidUntil is the expiry time of RefreshToken.
	RefreshTokenValidUntil time.Time
	// ReferenceNumber is the KSeF correlation identifier for the authentication
	// operation.
	ReferenceNumber string
}

// login has the steps that all kinds of authentication have in common.
type login struct {
	client       *ksef.Client
	pollInterval time.Duration
	pollTimeout  time.Duration
}

// How often and how long to ask KSeF whether the login is done.
const (
	pollInterval = time.Second
	pollTimeout  = 30 * time.Second
)

// Status codes of a login.
const (
	statusInProgress = 100
	statusDone       = 200
)

func newLogin(client *ksef.Client) login {
	return login{client: client, pollInterval: pollInterval, pollTimeout: pollTimeout}
}

func (l *login) getChallenge(ctx context.Context) (*challengeResponse, error) {
	var resp challengeResponse
	if err := l.do(ctx, ksef.Request{
		Method:     http.MethodPost,
		Path:       "/auth/challenge",
		Repeatable: true, // an unused challenge expires
	}, &resp); err != nil {
		return nil, fmt.Errorf("get challenge: %w", err)
	}
	return &resp, nil
}

// submit starts the authentication with the answer to the challenge.
func (l *login) submit(ctx context.Context, path, contentType string, answer []byte) (*authInitResponse, error) {
	var operation authInitResponse
	err := l.do(ctx, ksef.Request{
		Method: http.MethodPost,
		Path:   path,
		Header: http.Header{"Content-Type": {contentType}},
		Body:   answer,
		// KSeF accepts a challenge once and refuses the second request.
		Repeatable: true,
	}, &operation)
	return &operation, err
}

// finish waits until the authentication is done and returns the tokens.
func (l *login) finish(ctx context.Context, operation *authInitResponse) (*AuthResult, error) {
	if err := l.pollUntilDone(ctx, operation.ReferenceNumber, operation.AuthenticationToken.Token); err != nil {
		return nil, fmt.Errorf("poll status: %w", err)
	}

	var tokens authTokensResponse
	if err := l.do(ctx, ksef.Request{
		Method:      http.MethodPost,
		Path:        "/auth/token/redeem",
		AccessToken: operation.AuthenticationToken.Token,
		Repeatable:  true, // KSeF hands the tokens out once and refuses the second request
	}, &tokens); err != nil {
		return nil, fmt.Errorf("redeem tokens: %w", err)
	}
	return &AuthResult{
		AccessToken:            tokens.AccessToken.Token,
		AccessTokenValidUntil:  tokens.AccessToken.ValidUntil,
		RefreshToken:           tokens.RefreshToken.Token,
		RefreshTokenValidUntil: tokens.RefreshToken.ValidUntil,
		ReferenceNumber:        operation.ReferenceNumber,
	}, nil
}

func (l *login) pollUntilDone(ctx context.Context, referenceNumber, authToken string) error {
	deadline := time.Now().Add(l.pollTimeout)
	for {
		var resp authStatusResponse
		if err := l.do(ctx, ksef.Request{
			Method:      http.MethodGet,
			Path:        "/auth/" + referenceNumber,
			AccessToken: authToken,
		}, &resp); err != nil {
			return err
		}

		switch resp.Status.Code {
		case statusInProgress:
			// authentication in progress — continue polling
		case statusDone:
			return nil
		default:
			return fmt.Errorf("authentication failed (status %d): %s", resp.Status.Code, resp.Status.Description)
		}

		if time.Now().After(deadline) {
			return errors.New("timed out waiting for authentication to complete")
		}
		if err := sleepContext(ctx, l.pollInterval); err != nil {
			return err
		}
	}
}

// do sends a request and decodes the response into a pointer.
func (l *login) do(ctx context.Context, request ksef.Request, response any) error {
	body, err := l.client.Do(ctx, request)
	if err != nil {
		return err //nolint:wrapcheck // the callers say what failed
	}
	if err := json.Unmarshal(body, response); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// challengeResponse mirrors the POST /auth/challenge response body.
type challengeResponse struct {
	Challenge   string    `json:"challenge"`
	Timestamp   time.Time `json:"timestamp"`
	TimestampMs int64     `json:"timestampMs"`
}

// authInitResponse mirrors the 202 response body of POST /auth/ksef-token and
// POST /auth/xades-signature.
type authInitResponse struct {
	ReferenceNumber     string    `json:"referenceNumber"`
	AuthenticationToken tokenInfo `json:"authenticationToken"`
}

// tokenInfo mirrors the TokenInfo schema (used for both operation and access tokens).
type tokenInfo struct {
	Token      string    `json:"token"`
	ValidUntil time.Time `json:"validUntil"`
}

// authStatusResponse mirrors the GET /auth/{referenceNumber} response body.
type authStatusResponse struct {
	Status statusInfo `json:"status"`
}

// statusInfo mirrors the StatusInfo schema.
type statusInfo struct {
	Code        int32    `json:"code"`
	Description string   `json:"description"`
	Details     []string `json:"details"`
}

// authTokensResponse mirrors the POST /auth/token/redeem response body.
type authTokensResponse struct {
	AccessToken  tokenInfo `json:"accessToken"`
	RefreshToken tokenInfo `json:"refreshToken"`
}

// sleepContext sleeps for d, returning early if ctx is canceled.
func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the callers say what failed
	case <-t.C:
		return nil
	}
}
