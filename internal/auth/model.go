// Package auth implements TigerClub account authentication and session rules.
package auth

import (
	"context"
	"time"
)

// AccountType identifies the kind of login identifier.
type AccountType int32

const (
	AccountTypePhone AccountType = 1
	AccountTypeEmail AccountType = 2
)

// CredentialStatus is the lifecycle of an authentication credential.
type CredentialStatus int8

const (
	CredentialPending  CredentialStatus = 0
	CredentialActive   CredentialStatus = 1
	CredentialFailed   CredentialStatus = 2
	CredentialDisabled CredentialStatus = 3
)

// RegistrationStatus is the recoverable cross-service registration state.
type RegistrationStatus int8

const (
	RegistrationPendingProfile     RegistrationStatus = 0
	RegistrationProfileInitialized RegistrationStatus = 1
	RegistrationCredentialActive   RegistrationStatus = 2
	RegistrationCompleted          RegistrationStatus = 3
	RegistrationFailed             RegistrationStatus = 4
)

// Credential contains password verification material for one login identifier.
type Credential struct {
	ID           int64
	UserID       int64
	Account      string
	AccountType  AccountType
	PasswordHash string
	Status       CredentialStatus
}

// Registration stores the durable registration orchestration state.
type Registration struct {
	ID            int64
	UserID        int64
	AuthID        int64
	Nickname      string
	Status        RegistrationStatus
	RetryCount    int
	NextRetryAt   *time.Time
	LastErrorCode string
	ExpiredAt     time.Time
}

// RegistrationBundle joins a credential with its orchestration state.
type RegistrationBundle struct {
	Credential   Credential
	Registration Registration
	Created      bool
}

// Session is the MySQL source of truth for one login session.
type Session struct {
	ID               int64
	UserID           int64
	AccessTokenHash  string
	AccessExpiresAt  time.Time
	RefreshTokenHash string
	RefreshExpiresAt time.Time
	DeviceID         string
	DeviceName       string
	Version          int64
	LastSeenAt       *time.Time
	RevokedAt        *time.Time
	CreatedAt        time.Time
}

// Tokens contains secrets returned exactly once to the client.
type Tokens struct {
	UserID           int64
	SessionID        int64
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

// SessionIdentity is safe identity data returned after access validation.
type SessionIdentity struct {
	UserID          int64
	SessionID       int64
	AccessExpiresAt time.Time
}

// RegisterInput is the registration use-case input.
type RegisterInput struct {
	AccountType AccountType
	Account     string
	Password    string
	Nickname    string
	DeviceID    string
	DeviceName  string
}

// LoginInput is the password-login use-case input.
type LoginInput struct {
	AccountType AccountType
	Account     string
	Password    string
	DeviceID    string
	DeviceName  string
}

// NewRegistration is persisted when an account is first registered.
type NewRegistration struct {
	AccountType  AccountType
	Account      string
	PasswordHash string
	Salt         string
	Nickname     string
	ExpiredAt    time.Time
}

// Repository owns authentication data in MySQL.
type Repository interface {
	GetOrCreateRegistration(context.Context, NewRegistration) (RegistrationBundle, error)
	GetCredentialByAccount(context.Context, AccountType, string) (Credential, RegistrationStatus, error)
	UpdatePasswordHash(context.Context, int64, string, string, string) error
	AdvanceRegistration(context.Context, int64, RegistrationStatus, RegistrationStatus) error
	ActivateCredential(context.Context, int64) error
	CompleteRegistration(context.Context, int64) error
	RecordRegistrationFailure(context.Context, int64, string, time.Time) error
	ListRecoverableRegistrations(context.Context, int) ([]RegistrationBundle, error)
	MarkRegistrationFailed(context.Context, int64) error
	DeleteFailedRegistration(context.Context, int64) error
	CreateSession(context.Context, Session) (int64, error)
	GetSessionByAccessHash(context.Context, string) (Session, CredentialStatus, RegistrationStatus, error)
	GetSessionByRefreshHash(context.Context, string) (Session, CredentialStatus, RegistrationStatus, error)
	RotateAccessToken(context.Context, int64, int64, string, time.Time) (bool, error)
	RevokeSessionByAccessHash(context.Context, string, time.Time) (Session, bool, error)
}

// SessionCache caches derived session lookups in Redis.
type SessionCache interface {
	GetAccess(context.Context, string) (SessionIdentity, bool, error)
	SetAccess(context.Context, string, SessionIdentity, time.Duration) error
	DeleteAccess(context.Context, string) error
	SetRefresh(context.Context, string, SessionIdentity, time.Duration) error
	DeleteRefresh(context.Context, string) error
}

// FailureLimiter tracks account-scoped authentication failures.
type FailureLimiter interface {
	Check(context.Context, string) (time.Duration, error)
	RecordFailure(context.Context, string) (time.Duration, error)
	Reset(context.Context, string) error
}

// ProfileClient is the Auth-owned port into the User context.
type ProfileClient interface {
	InitializeProfile(context.Context, int64, string) error
	ActivateProfile(context.Context, int64) error
	DeletePendingProfile(context.Context, int64) (bool, error)
}
