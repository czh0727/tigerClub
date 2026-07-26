// Package traceid creates and propagates request correlation IDs.
package traceid

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
)

type contextKey struct{}

// New returns a random 128-bit trace identifier.
func New() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "trace-id-unavailable"
	}
	return hex.EncodeToString(value[:])
}

// Valid reports whether a caller-provided trace ID is safe to propagate.
func Valid(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') ||
			strings.ContainsRune("-_.", char)) {
			return false
		}
	}
	return true
}

// With stores a trace ID in context.
func With(ctx context.Context, value string) context.Context {
	if !Valid(value) {
		value = New()
	}
	return context.WithValue(ctx, contextKey{}, value)
}

// From returns the current trace ID or an empty string.
func From(ctx context.Context) string {
	value, _ := ctx.Value(contextKey{}).(string)
	return value
}
