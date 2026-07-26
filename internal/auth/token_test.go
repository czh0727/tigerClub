package auth

import "testing"

func TestTokenGenerator(t *testing.T) {
	t.Parallel()
	generator, err := NewTokenGenerator(32)
	if err != nil {
		t.Fatalf("NewTokenGenerator() error = %v", err)
	}
	accessOne, err := generator.Access()
	if err != nil {
		t.Fatalf("Access() error = %v", err)
	}
	accessTwo, err := generator.Access()
	if err != nil {
		t.Fatalf("Access() second error = %v", err)
	}
	refresh, err := generator.Refresh()
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if accessOne == accessTwo || TokenHash(accessOne) == TokenHash(accessTwo) {
		t.Fatal("generated access tokens must be unique")
	}
	if !IsAccessToken(accessOne) || IsRefreshToken(accessOne) {
		t.Fatal("access token shape validation failed")
	}
	if !IsRefreshToken(refresh) || IsAccessToken(refresh) {
		t.Fatal("refresh token shape validation failed")
	}
	if TokenHash(accessOne) == accessOne {
		t.Fatal("stored token digest must differ from raw token")
	}
}
