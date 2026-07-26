package auth

import "testing"

func TestNormalizeAccount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		accountType AccountType
		input       string
		want        string
		wantError   bool
	}{
		{name: "phone", accountType: AccountTypePhone, input: " +8613800000000 ", want: "+8613800000000"},
		{name: "email", accountType: AccountTypeEmail, input: " User@Example.COM ", want: "user@example.com"},
		{name: "phone requires country code", accountType: AccountTypePhone, input: "13800000000", wantError: true},
		{name: "email rejects display name", accountType: AccountTypeEmail, input: "User <user@example.com>", wantError: true},
		{name: "type required", accountType: 0, input: "user@example.com", wantError: true},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeAccount(test.accountType, test.input)
			if test.wantError {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeAccount() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("NormalizeAccount() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestValidateNickname(t *testing.T) {
	t.Parallel()
	got, err := ValidateNickname("  小虎  ")
	if err != nil {
		t.Fatalf("ValidateNickname() error = %v", err)
	}
	if got != "小虎" {
		t.Fatalf("ValidateNickname() = %q", got)
	}
	if _, err := ValidateNickname(""); err == nil {
		t.Fatal("empty nickname should fail")
	}
}
