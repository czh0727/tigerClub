package auth

import (
	"context"
	"testing"
)

func TestPasswordHasher(t *testing.T) {
	t.Parallel()
	hasher := newTestHasher(t, 64)
	password, err := hasher.NormalizeAndValidatePassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("NormalizeAndValidatePassword() error = %v", err)
	}
	hash, salt, err := hasher.Hash(context.Background(), password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if hash == "" || salt == "" {
		t.Fatal("hash and salt must not be empty")
	}
	match, needsUpgrade, err := hasher.Verify(context.Background(), password, hash)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if !match || needsUpgrade {
		t.Fatalf("Verify() match=%v needsUpgrade=%v", match, needsUpgrade)
	}
	match, _, err = hasher.Verify(context.Background(), "incorrect password phrase", hash)
	if err != nil {
		t.Fatalf("Verify(wrong) error = %v", err)
	}
	if match {
		t.Fatal("wrong password matched")
	}

	upgraded := newTestHasher(t, 96)
	match, needsUpgrade, err = upgraded.Verify(context.Background(), password, hash)
	if err != nil {
		t.Fatalf("Verify(upgrade) error = %v", err)
	}
	if !match || !needsUpgrade {
		t.Fatalf("Verify(upgrade) match=%v needsUpgrade=%v", match, needsUpgrade)
	}
}

func TestPasswordPolicy(t *testing.T) {
	t.Parallel()
	hasher := newTestHasher(t, 64)
	tests := []struct {
		name     string
		password string
	}{
		{name: "too short", password: "short password"},
		{name: "weak password", password: "passwordpassword"},
	}
	for _, test := range tests {
		if _, err := hasher.NormalizeAndValidatePassword(test.password); err == nil {
			t.Fatalf("%s should fail", test.name)
		}
	}
	if got, err := hasher.NormalizeAndValidatePassword("这是一个足够长的中文口令用于测试"); err != nil || got == "" {
		t.Fatalf("unicode password rejected: got=%q err=%v", got, err)
	}
}

func newTestHasher(t *testing.T, memory uint32) *PasswordHasher {
	t.Helper()
	hasher, err := NewPasswordHasher(PasswordParams{
		MemoryKiB:     memory,
		Iterations:    1,
		Parallelism:   1,
		SaltLength:    16,
		KeyLength:     32,
		MaxConcurrent: 2,
		MinChars:      15,
		MaxChars:      128,
		MaxBytes:      512,
	})
	if err != nil {
		t.Fatalf("NewPasswordHasher() error = %v", err)
	}
	return hasher
}
