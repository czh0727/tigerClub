package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/tigerclub/tigerclub/internal/apperror"
	"github.com/tigerclub/tigerclub/internal/observability"
)

// ServiceConfig contains authentication policy durations.
type ServiceConfig struct {
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	RegistrationTTL time.Duration
}

// Service coordinates authentication use cases.
type Service struct {
	repository Repository
	cache      SessionCache
	failures   FailureLimiter
	profiles   ProfileClient
	passwords  *PasswordHasher
	tokens     *TokenGenerator
	config     ServiceConfig
	dummyHash  string
	logger     *zap.Logger
	metrics    *observability.Metrics
	now        func() time.Time
}

// SetMetrics attaches bounded cache and reconciliation event metrics.
func (s *Service) SetMetrics(metrics *observability.Metrics) {
	s.metrics = metrics
}

// NewService creates an Auth application service.
func NewService(
	ctx context.Context,
	repository Repository,
	cache SessionCache,
	failures FailureLimiter,
	profiles ProfileClient,
	passwords *PasswordHasher,
	tokens *TokenGenerator,
	config ServiceConfig,
	logger *zap.Logger,
) (*Service, error) {
	if config.AccessTokenTTL <= 0 || config.RefreshTokenTTL <= config.AccessTokenTTL ||
		config.RegistrationTTL <= 0 {
		return nil, fmt.Errorf("invalid auth service durations")
	}
	dummyPassword := "TigerClub dummy password used only to equalize timing"
	dummyHash, _, err := passwords.Hash(ctx, dummyPassword)
	if err != nil {
		return nil, fmt.Errorf("create dummy password hash: %w", err)
	}
	return &Service{
		repository: repository,
		cache:      cache,
		failures:   failures,
		profiles:   profiles,
		passwords:  passwords,
		tokens:     tokens,
		config:     config,
		dummyHash:  dummyHash,
		logger:     logger,
		now:        time.Now,
	}, nil
}

// Register creates or resumes a user registration and automatically logs in.
func (s *Service) Register(ctx context.Context, input RegisterInput) (Tokens, error) {
	account, err := NormalizeAccount(input.AccountType, input.Account)
	if err != nil {
		return Tokens{}, err
	}
	nickname, err := ValidateNickname(input.Nickname)
	if err != nil {
		return Tokens{}, err
	}
	password, err := s.passwords.NormalizeAndValidatePassword(input.Password)
	if err != nil {
		return Tokens{}, err
	}
	passwordHash, salt, err := s.passwords.Hash(ctx, password)
	if err != nil {
		return Tokens{}, err
	}
	now := s.now().UTC()
	bundle, err := s.repository.GetOrCreateRegistration(ctx, NewRegistration{
		AccountType:  input.AccountType,
		Account:      account,
		PasswordHash: passwordHash,
		Salt:         salt,
		Nickname:     nickname,
		ExpiredAt:    now.Add(s.config.RegistrationTTL),
	})
	if err != nil {
		return Tokens{}, dependencyError("创建认证记录失败", err)
	}
	if !bundle.Created {
		if bundle.Registration.Status == RegistrationCompleted {
			return Tokens{}, apperror.New(apperror.CodeAccountExists, "登录标识已被注册")
		}
		if bundle.Registration.Status == RegistrationFailed {
			return Tokens{}, apperror.New(apperror.CodeRegistrationPending, "此前注册正在清理，请稍后重试")
		}
		match, _, verifyErr := s.passwords.Verify(ctx, password, bundle.Credential.PasswordHash)
		if verifyErr != nil {
			return Tokens{}, dependencyError("校验待恢复注册失败", verifyErr)
		}
		if !match || bundle.Registration.Nickname != nickname {
			return Tokens{}, apperror.New(apperror.CodeAccountExists, "登录标识已被注册")
		}
		if bundle.Registration.NextRetryAt != nil && bundle.Registration.NextRetryAt.After(now) {
			return Tokens{}, apperror.WithRetry(
				apperror.CodeRegistrationPending,
				"注册正在恢复，请稍后重试",
				time.Until(*bundle.Registration.NextRetryAt),
			)
		}
	}
	if err := s.resumeRegistration(ctx, &bundle); err != nil {
		return Tokens{}, err
	}
	return s.issueSession(ctx, bundle.Credential.UserID, input.DeviceID, input.DeviceName)
}

// Login verifies a password and creates an independent session.
func (s *Service) Login(ctx context.Context, input LoginInput) (Tokens, error) {
	account, err := NormalizeAccount(input.AccountType, input.Account)
	if err != nil {
		return Tokens{}, err
	}
	password, err := s.passwords.NormalizeAndValidatePassword(input.Password)
	if err != nil {
		return Tokens{}, err
	}
	failureKey := fmt.Sprintf("%d:%s", input.AccountType, account)
	cooldown, err := s.failures.Check(ctx, failureKey)
	if err != nil {
		return Tokens{}, dependencyError("登录保护暂时不可用", err)
	}
	if cooldown > 0 {
		return Tokens{}, apperror.WithRetry(
			apperror.CodeAccountCooldown,
			"登录尝试过多，请稍后重试",
			cooldown,
		)
	}

	credential, registrationStatus, err := s.repository.GetCredentialByAccount(
		ctx,
		input.AccountType,
		account,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_, _, _ = s.passwords.Verify(ctx, password, s.dummyHash)
			return Tokens{}, s.invalidLogin(ctx, failureKey)
		}
		return Tokens{}, dependencyError("读取认证凭据失败", err)
	}
	match, needsUpgrade, err := s.passwords.Verify(ctx, password, credential.PasswordHash)
	if err != nil {
		return Tokens{}, dependencyError("校验密码失败", err)
	}
	if !match {
		return Tokens{}, s.invalidLogin(ctx, failureKey)
	}
	if credential.Status != CredentialActive || registrationStatus != RegistrationCompleted {
		return Tokens{}, apperror.New(apperror.CodeRegistrationPending, "注册尚未完成，请稍后重试")
	}
	if err := s.failures.Reset(ctx, failureKey); err != nil {
		return Tokens{}, dependencyError("重置登录保护状态失败", err)
	}
	if needsUpgrade {
		newHash, salt, hashErr := s.passwords.Hash(ctx, password)
		if hashErr == nil {
			if updateErr := s.repository.UpdatePasswordHash(
				ctx,
				credential.UserID,
				credential.PasswordHash,
				newHash,
				salt,
			); updateErr != nil {
				s.logger.Warn(
					"password hash upgrade failed",
					zap.Int64("user_id", credential.UserID),
					zap.Error(updateErr),
				)
			}
		}
	}
	return s.issueSession(ctx, credential.UserID, input.DeviceID, input.DeviceName)
}

// Refresh replaces the one current access token and keeps refresh fixed.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	if !IsRefreshToken(refreshToken) {
		return Tokens{}, apperror.New(apperror.CodeRefreshInvalid, "refresh token 无效或已过期")
	}
	refreshHash := TokenHash(refreshToken)
	session, credentialStatus, registrationStatus, err := s.repository.GetSessionByRefreshHash(ctx, refreshHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Tokens{}, apperror.New(apperror.CodeRefreshInvalid, "refresh token 无效或已过期")
		}
		return Tokens{}, dependencyError("读取刷新会话失败", err)
	}
	now := s.now().UTC()
	if credentialStatus != CredentialActive ||
		registrationStatus != RegistrationCompleted ||
		session.RevokedAt != nil ||
		!session.RefreshExpiresAt.After(now) {
		return Tokens{}, apperror.New(apperror.CodeRefreshInvalid, "refresh token 无效或已过期")
	}
	accessToken, err := s.tokens.Access()
	if err != nil {
		return Tokens{}, apperror.Wrap(apperror.CodeInternal, "签发 access token 失败", err)
	}
	accessHash := TokenHash(accessToken)
	accessExpiresAt := now.Add(s.config.AccessTokenTTL)
	updated, err := s.repository.RotateAccessToken(
		ctx,
		session.ID,
		session.Version,
		accessHash,
		accessExpiresAt,
	)
	if err != nil {
		return Tokens{}, dependencyError("刷新会话失败", err)
	}
	if !updated {
		return Tokens{}, apperror.New(apperror.CodeRefreshConflict, "刷新请求发生并发冲突")
	}
	s.deleteAccessCache(ctx, session.AccessTokenHash)
	identity := SessionIdentity{
		UserID:          session.UserID,
		SessionID:       session.ID,
		AccessExpiresAt: accessExpiresAt,
	}
	s.setAccessCache(ctx, accessHash, identity, time.Until(accessExpiresAt))
	s.setRefreshCache(ctx, refreshHash, identity, time.Until(session.RefreshExpiresAt))
	return Tokens{
		UserID:           session.UserID,
		SessionID:        session.ID,
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		AccessExpiresAt:  accessExpiresAt,
		RefreshExpiresAt: session.RefreshExpiresAt,
	}, nil
}

// Logout idempotently revokes the current session.
func (s *Service) Logout(ctx context.Context, accessToken string) (bool, error) {
	if !IsAccessToken(accessToken) {
		return false, nil
	}
	accessHash := TokenHash(accessToken)
	session, revoked, err := s.repository.RevokeSessionByAccessHash(
		ctx,
		accessHash,
		s.now().UTC(),
	)
	if err != nil {
		return false, dependencyError("退出当前会话失败", err)
	}
	s.deleteAccessCache(ctx, accessHash)
	if session.RefreshTokenHash != "" {
		s.deleteRefreshCache(ctx, session.RefreshTokenHash)
	}
	return revoked, nil
}

// ValidateAccessToken resolves the trusted identity for a protected request.
func (s *Service) ValidateAccessToken(ctx context.Context, accessToken string) (SessionIdentity, error) {
	if !IsAccessToken(accessToken) {
		return SessionIdentity{}, apperror.New(apperror.CodeSessionInvalid, "access token 无效或已过期")
	}
	hash := TokenHash(accessToken)
	now := s.now().UTC()
	identity, hit, cacheErr := s.cache.GetAccess(ctx, hash)
	if cacheErr != nil {
		s.metrics.IncrementEvent("auth_cache", "access_error")
		s.logger.Warn("access cache read failed", zap.Error(cacheErr))
	} else if hit {
		s.metrics.IncrementEvent("auth_cache", "access_hit")
		if identity.AccessExpiresAt.After(now) {
			return identity, nil
		}
		s.deleteAccessCache(ctx, hash)
		return SessionIdentity{}, apperror.New(apperror.CodeSessionInvalid, "access token 无效或已过期")
	}
	s.metrics.IncrementEvent("auth_cache", "access_miss")
	session, credentialStatus, registrationStatus, err := s.repository.GetSessionByAccessHash(ctx, hash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SessionIdentity{}, apperror.New(apperror.CodeSessionInvalid, "access token 无效或已过期")
		}
		return SessionIdentity{}, dependencyError("校验登录会话失败", err)
	}
	if credentialStatus != CredentialActive ||
		registrationStatus != RegistrationCompleted ||
		session.RevokedAt != nil ||
		!session.AccessExpiresAt.After(now) {
		return SessionIdentity{}, apperror.New(apperror.CodeSessionInvalid, "access token 无效或已过期")
	}
	identity = SessionIdentity{
		UserID:          session.UserID,
		SessionID:       session.ID,
		AccessExpiresAt: session.AccessExpiresAt,
	}
	s.setAccessCache(ctx, hash, identity, time.Until(session.AccessExpiresAt))
	s.metrics.IncrementEvent("auth_cache", "access_rebuild")
	return identity, nil
}

// GetSession returns current session metadata after validating access.
func (s *Service) GetSession(ctx context.Context, accessToken string) (Session, error) {
	if _, err := s.ValidateAccessToken(ctx, accessToken); err != nil {
		return Session{}, err
	}
	session, credentialStatus, registrationStatus, err := s.repository.GetSessionByAccessHash(
		ctx,
		TokenHash(accessToken),
	)
	if err != nil {
		return Session{}, dependencyError("读取当前会话失败", err)
	}
	if credentialStatus != CredentialActive || registrationStatus != RegistrationCompleted {
		return Session{}, apperror.New(apperror.CodeSessionInvalid, "access token 无效或已过期")
	}
	return session, nil
}

// ReconcileOnce retries recoverable registrations and cleans expired pre-activation state.
func (s *Service) ReconcileOnce(ctx context.Context, limit int) error {
	bundles, err := s.repository.ListRecoverableRegistrations(ctx, limit)
	if err != nil {
		return dependencyError("读取待恢复注册失败", err)
	}
	now := s.now().UTC()
	if len(bundles) > 0 {
		s.metrics.IncrementEvent("registration", "reconcile_batch_nonempty")
	}
	for i := range bundles {
		bundle := &bundles[i]
		if !bundle.Registration.ExpiredAt.After(now) &&
			bundle.Registration.Status <= RegistrationProfileInitialized {
			if err := s.repository.MarkRegistrationFailed(ctx, bundle.Credential.UserID); err != nil {
				s.logger.Warn("mark registration failed", zap.Int64("user_id", bundle.Credential.UserID), zap.Error(err))
				continue
			}
			deleted, deleteErr := s.profiles.DeletePendingProfile(ctx, bundle.Credential.UserID)
			if deleteErr != nil {
				s.logger.Warn("delete pending profile", zap.Int64("user_id", bundle.Credential.UserID), zap.Error(deleteErr))
				continue
			}
			if deleted || bundle.Registration.Status == RegistrationPendingProfile {
				if err := s.repository.DeleteFailedRegistration(ctx, bundle.Credential.UserID); err != nil {
					s.logger.Warn("delete failed registration", zap.Int64("user_id", bundle.Credential.UserID), zap.Error(err))
				}
			}
			continue
		}
		if err := s.resumeRegistration(ctx, bundle); err != nil {
			s.logger.Warn(
				"reconcile registration failed",
				zap.Int64("user_id", bundle.Credential.UserID),
				zap.Error(err),
			)
		}
	}
	return nil
}

func (s *Service) resumeRegistration(ctx context.Context, bundle *RegistrationBundle) error {
	userID := bundle.Credential.UserID
	if bundle.Registration.Status == RegistrationPendingProfile {
		if err := s.profiles.InitializeProfile(ctx, userID, bundle.Registration.Nickname); err != nil {
			s.recordRegistrationFailure(ctx, bundle, err)
			return apperror.Wrap(apperror.CodeRegistrationPending, "用户资料初始化失败，请稍后重试", err)
		}
		if err := s.repository.AdvanceRegistration(
			ctx,
			userID,
			RegistrationPendingProfile,
			RegistrationProfileInitialized,
		); err != nil {
			return dependencyError("推进注册状态失败", err)
		}
		bundle.Registration.Status = RegistrationProfileInitialized
	}
	if bundle.Registration.Status == RegistrationProfileInitialized {
		if err := s.repository.ActivateCredential(ctx, userID); err != nil {
			return dependencyError("激活认证凭据失败", err)
		}
		bundle.Credential.Status = CredentialActive
		bundle.Registration.Status = RegistrationCredentialActive
	}
	if bundle.Registration.Status == RegistrationCredentialActive {
		if err := s.profiles.ActivateProfile(ctx, userID); err != nil {
			s.recordRegistrationFailure(ctx, bundle, err)
			return apperror.Wrap(apperror.CodeRegistrationPending, "用户资料激活失败，请稍后重试", err)
		}
		if err := s.repository.CompleteRegistration(ctx, userID); err != nil {
			return dependencyError("完成注册状态失败", err)
		}
		bundle.Registration.Status = RegistrationCompleted
	}
	if bundle.Registration.Status != RegistrationCompleted {
		return apperror.New(apperror.CodeRegistrationPending, "注册尚未完成，请稍后重试")
	}
	return nil
}

func (s *Service) issueSession(
	ctx context.Context,
	userID int64,
	deviceID string,
	deviceName string,
) (Tokens, error) {
	if len(deviceID) > 128 || len(deviceName) > 128 {
		return Tokens{}, apperror.New(apperror.CodeInvalidArgument, "设备信息长度不能超过 128 字节")
	}
	accessToken, err := s.tokens.Access()
	if err != nil {
		return Tokens{}, apperror.Wrap(apperror.CodeInternal, "签发 access token 失败", err)
	}
	refreshToken, err := s.tokens.Refresh()
	if err != nil {
		return Tokens{}, apperror.Wrap(apperror.CodeInternal, "签发 refresh token 失败", err)
	}
	now := s.now().UTC()
	accessExpiresAt := now.Add(s.config.AccessTokenTTL)
	refreshExpiresAt := now.Add(s.config.RefreshTokenTTL)
	session := Session{
		UserID:           userID,
		AccessTokenHash:  TokenHash(accessToken),
		AccessExpiresAt:  accessExpiresAt,
		RefreshTokenHash: TokenHash(refreshToken),
		RefreshExpiresAt: refreshExpiresAt,
		DeviceID:         deviceID,
		DeviceName:       deviceName,
		CreatedAt:        now,
	}
	sessionID, err := s.repository.CreateSession(ctx, session)
	if err != nil {
		return Tokens{}, dependencyError("创建登录会话失败", err)
	}
	identity := SessionIdentity{
		UserID:          userID,
		SessionID:       sessionID,
		AccessExpiresAt: accessExpiresAt,
	}
	s.setAccessCache(ctx, session.AccessTokenHash, identity, s.config.AccessTokenTTL)
	s.setRefreshCache(ctx, session.RefreshTokenHash, identity, s.config.RefreshTokenTTL)
	return Tokens{
		UserID:           userID,
		SessionID:        sessionID,
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		AccessExpiresAt:  accessExpiresAt,
		RefreshExpiresAt: refreshExpiresAt,
	}, nil
}

func (s *Service) invalidLogin(ctx context.Context, failureKey string) error {
	cooldown, err := s.failures.RecordFailure(ctx, failureKey)
	if err != nil {
		return dependencyError("记录登录失败状态失败", err)
	}
	if cooldown > 0 {
		return apperror.WithRetry(
			apperror.CodeAccountCooldown,
			"登录尝试过多，请稍后重试",
			cooldown,
		)
	}
	return apperror.New(apperror.CodeInvalidCredentials, "账号或密码错误")
}

func (s *Service) recordRegistrationFailure(ctx context.Context, bundle *RegistrationBundle, cause error) {
	delay := registrationBackoff(bundle.Registration.RetryCount)
	if err := s.repository.RecordRegistrationFailure(
		ctx,
		bundle.Credential.UserID,
		apperror.CodeDependencyUnavailable,
		s.now().UTC().Add(delay),
	); err != nil {
		s.logger.Warn(
			"record registration failure failed",
			zap.Int64("user_id", bundle.Credential.UserID),
			zap.Error(err),
			zap.NamedError("cause", cause),
		)
	}
}

func registrationBackoff(retryCount int) time.Duration {
	switch {
	case retryCount <= 0:
		return 5 * time.Second
	case retryCount == 1:
		return 15 * time.Second
	case retryCount == 2:
		return 30 * time.Second
	case retryCount == 3:
		return time.Minute
	default:
		return 5 * time.Minute
	}
}

func (s *Service) setAccessCache(
	ctx context.Context,
	hash string,
	identity SessionIdentity,
	ttl time.Duration,
) {
	if err := s.cache.SetAccess(ctx, hash, identity, ttl); err != nil {
		s.metrics.IncrementEvent("auth_cache", "access_write_error")
		s.logger.Warn(
			"access cache write failed",
			zap.Int64("session_id", identity.SessionID),
			zap.Error(err),
		)
	}
}

func (s *Service) setRefreshCache(
	ctx context.Context,
	hash string,
	identity SessionIdentity,
	ttl time.Duration,
) {
	if err := s.cache.SetRefresh(ctx, hash, identity, ttl); err != nil {
		s.metrics.IncrementEvent("auth_cache", "refresh_write_error")
		s.logger.Warn(
			"refresh cache write failed",
			zap.Int64("session_id", identity.SessionID),
			zap.Error(err),
		)
	}
}

func (s *Service) deleteAccessCache(ctx context.Context, hash string) {
	if err := s.cache.DeleteAccess(ctx, hash); err != nil {
		s.metrics.IncrementEvent("auth_cache", "access_delete_error")
		s.logger.Warn("access cache delete failed", zap.Error(err))
	}
}

func (s *Service) deleteRefreshCache(ctx context.Context, hash string) {
	if err := s.cache.DeleteRefresh(ctx, hash); err != nil {
		s.metrics.IncrementEvent("auth_cache", "refresh_delete_error")
		s.logger.Warn("refresh cache delete failed", zap.Error(err))
	}
}

func dependencyError(message string, err error) error {
	if appErr, ok := apperror.As(err); ok {
		return appErr
	}
	return apperror.Wrap(apperror.CodeDependencyUnavailable, message, err)
}
