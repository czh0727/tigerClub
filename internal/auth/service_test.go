package auth

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/tigerclub/tigerclub/internal/apperror"
)

func TestServiceRegistrationSessionRefreshAndLogout(t *testing.T) {
	t.Parallel()
	service, repository, _, _ := newServiceFixture(t)
	ctx := context.Background()
	input := RegisterInput{
		AccountType: AccountTypeEmail,
		Account:     "Tiger@Example.com",
		Password:    "correct horse battery staple",
		Nickname:    "小虎",
		DeviceID:    "device-1",
		DeviceName:  "测试设备",
	}
	tokens, err := service.Register(ctx, input)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if !IsAccessToken(tokens.AccessToken) || !IsRefreshToken(tokens.RefreshToken) {
		t.Fatalf("unexpected tokens: %+v", tokens)
	}
	if repository.registration.Status != RegistrationCompleted ||
		repository.credential.Status != CredentialActive {
		t.Fatalf(
			"registration state credential=%d registration=%d",
			repository.credential.Status,
			repository.registration.Status,
		)
	}
	identity, err := service.ValidateAccessToken(ctx, tokens.AccessToken)
	if err != nil {
		t.Fatalf("ValidateAccessToken() error = %v", err)
	}
	if identity.UserID != tokens.UserID || identity.SessionID != tokens.SessionID {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	refreshed, err := service.Refresh(ctx, tokens.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if refreshed.RefreshToken != tokens.RefreshToken {
		t.Fatal("fixed refresh token changed")
	}
	if refreshed.AccessToken == tokens.AccessToken {
		t.Fatal("access token was not replaced")
	}
	if _, err := service.ValidateAccessToken(ctx, tokens.AccessToken); !apperror.IsCode(err, apperror.CodeSessionInvalid) {
		t.Fatalf("old access token error = %v", err)
	}
	if _, err := service.ValidateAccessToken(ctx, refreshed.AccessToken); err != nil {
		t.Fatalf("new access token invalid: %v", err)
	}
	revoked, err := service.Logout(ctx, refreshed.AccessToken)
	if err != nil || !revoked {
		t.Fatalf("Logout() revoked=%v err=%v", revoked, err)
	}
	if _, err := service.ValidateAccessToken(ctx, refreshed.AccessToken); !apperror.IsCode(err, apperror.CodeSessionInvalid) {
		t.Fatalf("revoked access token error = %v", err)
	}
	if _, err := service.Refresh(ctx, tokens.RefreshToken); !apperror.IsCode(err, apperror.CodeRefreshInvalid) {
		t.Fatalf("revoked refresh token error = %v", err)
	}
	if _, err := service.Logout(ctx, refreshed.AccessToken); err != nil {
		t.Fatalf("idempotent Logout() error = %v", err)
	}
}

func TestServiceRegistrationCanResumeAfterProfileFailure(t *testing.T) {
	t.Parallel()
	service, repository, _, profiles := newServiceFixture(t)
	profiles.failInitialize = true
	input := RegisterInput{
		AccountType: AccountTypePhone,
		Account:     "+8613800000001",
		Password:    "correct horse battery staple",
		Nickname:    "恢复用户",
	}
	if _, err := service.Register(context.Background(), input); !apperror.IsCode(err, apperror.CodeRegistrationPending) {
		t.Fatalf("first Register() error = %v", err)
	}
	if repository.registration.Status != RegistrationPendingProfile {
		t.Fatalf("registration status = %d", repository.registration.Status)
	}
	profiles.failInitialize = false
	repository.mu.Lock()
	repository.registration.NextRetryAt = nil
	repository.mu.Unlock()
	if _, err := service.Register(context.Background(), input); err != nil {
		t.Fatalf("resumed Register() error = %v", err)
	}
	if repository.registration.Status != RegistrationCompleted || !profiles.active {
		t.Fatalf("registration did not complete: %+v active=%v", repository.registration, profiles.active)
	}
	if _, err := service.Register(context.Background(), input); !apperror.IsCode(err, apperror.CodeAccountExists) {
		t.Fatalf("duplicate completed Register() error = %v", err)
	}
}

func TestServiceLoginFailureAndSuccess(t *testing.T) {
	t.Parallel()
	service, _, failures, _ := newServiceFixture(t)
	input := RegisterInput{
		AccountType: AccountTypeEmail,
		Account:     "login@example.com",
		Password:    "correct horse battery staple",
		Nickname:    "登录用户",
	}
	if _, err := service.Register(context.Background(), input); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	_, err := service.Login(context.Background(), LoginInput{
		AccountType: input.AccountType,
		Account:     input.Account,
		Password:    "incorrect password phrase",
	})
	if !apperror.IsCode(err, apperror.CodeInvalidCredentials) {
		t.Fatalf("wrong password error = %v", err)
	}
	if failures.count == 0 {
		t.Fatal("login failure was not recorded")
	}
	tokens, err := service.Login(context.Background(), LoginInput{
		AccountType: input.AccountType,
		Account:     input.Account,
		Password:    input.Password,
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if tokens.UserID == 0 || failures.count != 0 {
		t.Fatalf("successful login tokens=%+v failure_count=%d", tokens, failures.count)
	}
}

func TestServiceLoginDoesNotRevealMissingAccount(t *testing.T) {
	t.Parallel()
	service, _, failures, _ := newServiceFixture(t)
	_, err := service.Login(context.Background(), LoginInput{
		AccountType: AccountTypeEmail,
		Account:     "missing@example.com",
		Password:    "incorrect password phrase",
	})
	if !apperror.IsCode(err, apperror.CodeInvalidCredentials) {
		t.Fatalf("missing account error = %v", err)
	}
	if failures.count != 1 {
		t.Fatalf("missing account failure count = %d", failures.count)
	}
}

func newServiceFixture(
	t *testing.T,
) (*Service, *memoryRepository, *memoryFailures, *memoryProfiles) {
	t.Helper()
	repository := &memoryRepository{
		sessionsByAccess:  map[string]*Session{},
		sessionsByRefresh: map[string]*Session{},
		nextID:            1000,
	}
	cache := &memoryCache{access: map[string]SessionIdentity{}, refresh: map[string]SessionIdentity{}}
	failures := &memoryFailures{}
	profiles := &memoryProfiles{}
	hasher := newTestHasher(t, 64)
	generator, err := NewTokenGenerator(32)
	if err != nil {
		t.Fatalf("NewTokenGenerator() error = %v", err)
	}
	service, err := NewService(
		context.Background(),
		repository,
		cache,
		failures,
		profiles,
		hasher,
		generator,
		ServiceConfig{
			AccessTokenTTL:  15 * time.Minute,
			RefreshTokenTTL: 30 * 24 * time.Hour,
			RegistrationTTL: time.Hour,
		},
		zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service, repository, failures, profiles
}

type memoryRepository struct {
	mu                sync.Mutex
	credential        Credential
	registration      Registration
	sessionsByAccess  map[string]*Session
	sessionsByRefresh map[string]*Session
	nextID            int64
}

func (r *memoryRepository) GetOrCreateRegistration(
	_ context.Context,
	input NewRegistration,
) (RegistrationBundle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.credential.ID != 0 {
		return RegistrationBundle{Credential: r.credential, Registration: r.registration}, nil
	}
	r.nextID++
	userID := r.nextID
	r.credential = Credential{
		ID:           userID + 100,
		UserID:       userID,
		Account:      input.Account,
		AccountType:  input.AccountType,
		PasswordHash: input.PasswordHash,
		Status:       CredentialPending,
	}
	r.registration = Registration{
		ID:        userID + 200,
		UserID:    userID,
		AuthID:    r.credential.ID,
		Nickname:  input.Nickname,
		Status:    RegistrationPendingProfile,
		ExpiredAt: input.ExpiredAt,
	}
	return RegistrationBundle{
		Credential:   r.credential,
		Registration: r.registration,
		Created:      true,
	}, nil
}

func (r *memoryRepository) GetCredentialByAccount(
	_ context.Context,
	accountType AccountType,
	account string,
) (Credential, RegistrationStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.credential.ID == 0 ||
		r.credential.AccountType != accountType ||
		r.credential.Account != account {
		return Credential{}, 0, fmt.Errorf("credential: %w", sql.ErrNoRows)
	}
	return r.credential, r.registration.Status, nil
}

func (r *memoryRepository) UpdatePasswordHash(
	_ context.Context,
	_ int64,
	oldHash string,
	newHash string,
	_ string,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.credential.PasswordHash == oldHash {
		r.credential.PasswordHash = newHash
	}
	return nil
}

func (r *memoryRepository) AdvanceRegistration(
	_ context.Context,
	_ int64,
	from RegistrationStatus,
	to RegistrationStatus,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.registration.Status != from {
		return fmt.Errorf("registration state conflict")
	}
	r.registration.Status = to
	r.registration.NextRetryAt = nil
	return nil
}

func (r *memoryRepository) ActivateCredential(context.Context, int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.credential.Status != CredentialPending ||
		r.registration.Status != RegistrationProfileInitialized {
		return fmt.Errorf("activation conflict")
	}
	r.credential.Status = CredentialActive
	r.registration.Status = RegistrationCredentialActive
	return nil
}

func (r *memoryRepository) CompleteRegistration(ctx context.Context, userID int64) error {
	return r.AdvanceRegistration(ctx, userID, RegistrationCredentialActive, RegistrationCompleted)
}

func (r *memoryRepository) RecordRegistrationFailure(
	_ context.Context,
	_ int64,
	code string,
	next time.Time,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registration.RetryCount++
	r.registration.LastErrorCode = code
	r.registration.NextRetryAt = &next
	return nil
}

func (r *memoryRepository) ListRecoverableRegistrations(context.Context, int) ([]RegistrationBundle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.registration.Status >= RegistrationCompleted {
		return nil, nil
	}
	return []RegistrationBundle{{Credential: r.credential, Registration: r.registration}}, nil
}

func (r *memoryRepository) MarkRegistrationFailed(context.Context, int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registration.Status = RegistrationFailed
	r.credential.Status = CredentialFailed
	return nil
}

func (r *memoryRepository) DeleteFailedRegistration(context.Context, int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registration = Registration{}
	r.credential = Credential{}
	return nil
}

func (r *memoryRepository) CreateSession(_ context.Context, session Session) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextID++
	session.ID = r.nextID
	copyValue := session
	r.sessionsByAccess[session.AccessTokenHash] = &copyValue
	r.sessionsByRefresh[session.RefreshTokenHash] = &copyValue
	return session.ID, nil
}

func (r *memoryRepository) GetSessionByAccessHash(
	_ context.Context,
	hash string,
) (Session, CredentialStatus, RegistrationStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessionsByAccess[hash]
	if !ok {
		return Session{}, 0, 0, fmt.Errorf("session: %w", sql.ErrNoRows)
	}
	return *session, r.credential.Status, r.registration.Status, nil
}

func (r *memoryRepository) GetSessionByRefreshHash(
	_ context.Context,
	hash string,
) (Session, CredentialStatus, RegistrationStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessionsByRefresh[hash]
	if !ok {
		return Session{}, 0, 0, fmt.Errorf("session: %w", sql.ErrNoRows)
	}
	return *session, r.credential.Status, r.registration.Status, nil
}

func (r *memoryRepository) RotateAccessToken(
	_ context.Context,
	sessionID int64,
	version int64,
	hash string,
	expiresAt time.Time,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var session *Session
	for _, candidate := range r.sessionsByAccess {
		if candidate.ID == sessionID {
			session = candidate
			break
		}
	}
	if session == nil || session.Version != version || session.RevokedAt != nil {
		return false, nil
	}
	delete(r.sessionsByAccess, session.AccessTokenHash)
	session.AccessTokenHash = hash
	session.AccessExpiresAt = expiresAt
	session.Version++
	r.sessionsByAccess[hash] = session
	r.sessionsByRefresh[session.RefreshTokenHash] = session
	return true, nil
}

func (r *memoryRepository) RevokeSessionByAccessHash(
	_ context.Context,
	hash string,
	revokedAt time.Time,
) (Session, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessionsByAccess[hash]
	if !ok {
		return Session{}, false, nil
	}
	if session.RevokedAt != nil {
		return *session, false, nil
	}
	session.RevokedAt = &revokedAt
	return *session, true, nil
}

type memoryCache struct {
	mu      sync.Mutex
	access  map[string]SessionIdentity
	refresh map[string]SessionIdentity
}

func (c *memoryCache) GetAccess(
	_ context.Context,
	hash string,
) (SessionIdentity, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.access[hash]
	return value, ok, nil
}

func (c *memoryCache) SetAccess(
	_ context.Context,
	hash string,
	identity SessionIdentity,
	_ time.Duration,
) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.access[hash] = identity
	return nil
}

func (c *memoryCache) DeleteAccess(_ context.Context, hash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.access, hash)
	return nil
}

func (c *memoryCache) SetRefresh(
	_ context.Context,
	hash string,
	identity SessionIdentity,
	_ time.Duration,
) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refresh[hash] = identity
	return nil
}

func (c *memoryCache) DeleteRefresh(_ context.Context, hash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.refresh, hash)
	return nil
}

type memoryFailures struct {
	mu       sync.Mutex
	count    int
	cooldown time.Duration
}

func (f *memoryFailures) Check(context.Context, string) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cooldown, nil
}

func (f *memoryFailures) RecordFailure(context.Context, string) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count++
	return f.cooldown, nil
}

func (f *memoryFailures) Reset(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count = 0
	f.cooldown = 0
	return nil
}

type memoryProfiles struct {
	mu             sync.Mutex
	initialized    bool
	active         bool
	failInitialize bool
}

func (p *memoryProfiles) InitializeProfile(context.Context, int64, string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failInitialize {
		return fmt.Errorf("user service unavailable")
	}
	p.initialized = true
	return nil
}

func (p *memoryProfiles) ActivateProfile(context.Context, int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.initialized {
		return fmt.Errorf("profile not initialized")
	}
	p.active = true
	return nil
}

func (p *memoryProfiles) DeletePendingProfile(context.Context, int64) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active {
		return false, nil
	}
	deleted := p.initialized
	p.initialized = false
	return deleted, nil
}
