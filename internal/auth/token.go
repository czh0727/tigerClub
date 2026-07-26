package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// TokenGenerator creates typed opaque token secrets.
type TokenGenerator struct {
	randomBytes int
}

// NewTokenGenerator creates a generator with at least 256 bits of entropy.
func NewTokenGenerator(randomBytes int) (*TokenGenerator, error) {
	if randomBytes < 32 {
		return nil, fmt.Errorf("token entropy must be at least 32 bytes")
	}
	return &TokenGenerator{randomBytes: randomBytes}, nil
}

// Access creates a new access token.
func (g *TokenGenerator) Access() (string, error) {
	return g.generate("tc_at_")
}

// Refresh creates a new refresh token.
func (g *TokenGenerator) Refresh() (string, error) {
	return g.generate("tc_rt_")
}

func (g *TokenGenerator) generate(prefix string) (string, error) {
	value := make([]byte, g.randomBytes)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(value), nil
}

// TokenHash returns the lowercase SHA-256 digest used in storage keys.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IsAccessToken performs cheap token shape validation before storage lookup.
func IsAccessToken(token string) bool {
	return validToken(token, "tc_at_")
}

// IsRefreshToken performs cheap token shape validation before storage lookup.
func IsRefreshToken(token string) bool {
	return validToken(token, "tc_rt_")
}

func validToken(token, prefix string) bool {
	if !strings.HasPrefix(token, prefix) {
		return false
	}
	raw := strings.TrimPrefix(token, prefix)
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) >= 32
}
