// Package mysqlrepo persists Auth-owned state in MySQL.
package mysqlrepo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"

	"github.com/tigerclub/tigerclub/internal/auth"
)

// Repository is the MySQL implementation of auth.Repository.
type Repository struct {
	db      *sql.DB
	timeout time.Duration
}

// New creates an Auth repository.
func New(db *sql.DB, timeout time.Duration) *Repository {
	return &Repository{db: db, timeout: timeout}
}

// GetOrCreateRegistration atomically creates the local half of registration.
func (r *Repository) GetOrCreateRegistration(ctx context.Context, input auth.NewRegistration) (auth.RegistrationBundle, error) {
	existing, err := r.getRegistrationByAccount(ctx, input.AccountType, input.Account)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return auth.RegistrationBundle{}, err
	}

	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return auth.RegistrationBundle{}, fmt.Errorf("begin registration transaction: %w", err)
	}
	defer tx.Rollback()

	userID, err := nextID(opCtx, tx, "user")
	if err != nil {
		return auth.RegistrationBundle{}, err
	}
	authID, err := nextID(opCtx, tx, "user_auth")
	if err != nil {
		return auth.RegistrationBundle{}, err
	}
	registrationID, err := nextID(opCtx, tx, "user_registration")
	if err != nil {
		return auth.RegistrationBundle{}, err
	}

	_, err = tx.ExecContext(
		opCtx,
		`INSERT INTO user_auth(
			id, user_id, account, account_type, password_hash, salt, status
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		authID,
		userID,
		input.Account,
		input.AccountType,
		input.PasswordHash,
		input.Salt,
		auth.CredentialPending,
	)
	if err != nil {
		if isDuplicate(err) {
			_ = tx.Rollback()
			return r.getRegistrationByAccount(ctx, input.AccountType, input.Account)
		}
		return auth.RegistrationBundle{}, fmt.Errorf("insert user_auth: %w", err)
	}
	_, err = tx.ExecContext(
		opCtx,
		`INSERT INTO user_registration(
			id, user_id, auth_id, nickname, status, expired_at
		) VALUES (?, ?, ?, ?, ?, ?)`,
		registrationID,
		userID,
		authID,
		input.Nickname,
		auth.RegistrationPendingProfile,
		input.ExpiredAt.UTC(),
	)
	if err != nil {
		return auth.RegistrationBundle{}, fmt.Errorf("insert user_registration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return auth.RegistrationBundle{}, fmt.Errorf("commit registration: %w", err)
	}
	return auth.RegistrationBundle{
		Credential: auth.Credential{
			ID:           authID,
			UserID:       userID,
			Account:      input.Account,
			AccountType:  input.AccountType,
			PasswordHash: input.PasswordHash,
			Status:       auth.CredentialPending,
		},
		Registration: auth.Registration{
			ID:        registrationID,
			UserID:    userID,
			AuthID:    authID,
			Nickname:  input.Nickname,
			Status:    auth.RegistrationPendingProfile,
			ExpiredAt: input.ExpiredAt.UTC(),
		},
		Created: true,
	}, nil
}

// GetCredentialByAccount finds login material and its registration state.
func (r *Repository) GetCredentialByAccount(
	ctx context.Context,
	accountType auth.AccountType,
	account string,
) (auth.Credential, auth.RegistrationStatus, error) {
	bundle, err := r.getRegistrationByAccount(ctx, accountType, account)
	if err != nil {
		return auth.Credential{}, 0, err
	}
	return bundle.Credential, bundle.Registration.Status, nil
}

func (r *Repository) getRegistrationByAccount(
	ctx context.Context,
	accountType auth.AccountType,
	account string,
) (auth.RegistrationBundle, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	var bundle auth.RegistrationBundle
	var nextRetryAt sql.NullTime
	err := r.db.QueryRowContext(
		opCtx,
		`SELECT
			a.id, a.user_id, a.account, a.account_type, a.password_hash, a.status,
			r.id, r.auth_id, r.nickname, r.status, r.retry_count,
			r.next_retry_at, COALESCE(r.last_error_code, ''), r.expired_at
		FROM user_auth AS a
		JOIN user_registration AS r ON r.auth_id = a.id
		WHERE a.account_type = ? AND a.account = ?
		LIMIT 1`,
		accountType,
		account,
	).Scan(
		&bundle.Credential.ID,
		&bundle.Credential.UserID,
		&bundle.Credential.Account,
		&bundle.Credential.AccountType,
		&bundle.Credential.PasswordHash,
		&bundle.Credential.Status,
		&bundle.Registration.ID,
		&bundle.Registration.AuthID,
		&bundle.Registration.Nickname,
		&bundle.Registration.Status,
		&bundle.Registration.RetryCount,
		&nextRetryAt,
		&bundle.Registration.LastErrorCode,
		&bundle.Registration.ExpiredAt,
	)
	if err != nil {
		return auth.RegistrationBundle{}, fmt.Errorf("find registration by account: %w", err)
	}
	bundle.Registration.UserID = bundle.Credential.UserID
	if nextRetryAt.Valid {
		value := nextRetryAt.Time
		bundle.Registration.NextRetryAt = &value
	}
	return bundle, nil
}

// UpdatePasswordHash upgrades a password hash using an old-hash condition.
func (r *Repository) UpdatePasswordHash(
	ctx context.Context,
	userID int64,
	oldHash string,
	newHash string,
	salt string,
) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	_, err := r.db.ExecContext(
		opCtx,
		`UPDATE user_auth
		SET password_hash = ?, salt = ?
		WHERE user_id = ? AND password_hash = ? AND status = ?`,
		newHash,
		salt,
		userID,
		oldHash,
		auth.CredentialActive,
	)
	if err != nil {
		return fmt.Errorf("upgrade password hash: %w", err)
	}
	return nil
}

// AdvanceRegistration performs a conditional registration state transition.
func (r *Repository) AdvanceRegistration(
	ctx context.Context,
	userID int64,
	from auth.RegistrationStatus,
	to auth.RegistrationStatus,
) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	result, err := r.db.ExecContext(
		opCtx,
		`UPDATE user_registration
		SET status = ?, last_error_code = NULL, next_retry_at = NULL
		WHERE user_id = ? AND status = ?`,
		to,
		userID,
		from,
	)
	if err != nil {
		return fmt.Errorf("advance registration: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read registration transition result: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("registration state conflict: user_id=%d from=%d to=%d", userID, from, to)
	}
	return nil
}

// ActivateCredential atomically activates the credential and advances registration.
func (r *Repository) ActivateCredential(ctx context.Context, userID int64) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin credential activation: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(
		opCtx,
		`UPDATE user_auth SET status = ? WHERE user_id = ? AND status = ?`,
		auth.CredentialActive,
		userID,
		auth.CredentialPending,
	)
	if err != nil {
		return fmt.Errorf("activate credential: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return fmt.Errorf("credential activation conflict: user_id=%d", userID)
	}
	result, err = tx.ExecContext(
		opCtx,
		`UPDATE user_registration SET status = ?, last_error_code = NULL, next_retry_at = NULL
		WHERE user_id = ? AND status = ?`,
		auth.RegistrationCredentialActive,
		userID,
		auth.RegistrationProfileInitialized,
	)
	if err != nil {
		return fmt.Errorf("advance activated registration: %w", err)
	}
	affected, err = result.RowsAffected()
	if err != nil || affected != 1 {
		return fmt.Errorf("registration activation conflict: user_id=%d", userID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit credential activation: %w", err)
	}
	return nil
}

// CompleteRegistration marks a fully initialized registration complete.
func (r *Repository) CompleteRegistration(ctx context.Context, userID int64) error {
	return r.AdvanceRegistration(
		ctx,
		userID,
		auth.RegistrationCredentialActive,
		auth.RegistrationCompleted,
	)
}

// RecordRegistrationFailure records a retryable orchestration failure.
func (r *Repository) RecordRegistrationFailure(
	ctx context.Context,
	userID int64,
	errorCode string,
	nextRetryAt time.Time,
) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	_, err := r.db.ExecContext(
		opCtx,
		`UPDATE user_registration
		SET retry_count = retry_count + 1, last_error_code = ?, next_retry_at = ?
		WHERE user_id = ? AND status IN (?, ?, ?)`,
		errorCode,
		nextRetryAt.UTC(),
		userID,
		auth.RegistrationPendingProfile,
		auth.RegistrationProfileInitialized,
		auth.RegistrationCredentialActive,
	)
	if err != nil {
		return fmt.Errorf("record registration failure: %w", err)
	}
	return nil
}

// ListRecoverableRegistrations returns due registrations for compensation.
func (r *Repository) ListRecoverableRegistrations(ctx context.Context, limit int) ([]auth.RegistrationBundle, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	rows, err := r.db.QueryContext(
		opCtx,
		`SELECT
			a.id, a.user_id, a.account, a.account_type, a.password_hash, a.status,
			r.id, r.auth_id, r.nickname, r.status, r.retry_count,
			r.next_retry_at, COALESCE(r.last_error_code, ''), r.expired_at
		FROM user_registration AS r
		JOIN user_auth AS a ON a.id = r.auth_id
		WHERE r.status IN (?, ?, ?)
		  AND (r.next_retry_at IS NULL OR r.next_retry_at <= UTC_TIMESTAMP(6))
		ORDER BY r.updated_at
		LIMIT ?`,
		auth.RegistrationPendingProfile,
		auth.RegistrationProfileInitialized,
		auth.RegistrationCredentialActive,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list recoverable registrations: %w", err)
	}
	defer rows.Close()
	var bundles []auth.RegistrationBundle
	for rows.Next() {
		var bundle auth.RegistrationBundle
		var nextRetryAt sql.NullTime
		if err := rows.Scan(
			&bundle.Credential.ID,
			&bundle.Credential.UserID,
			&bundle.Credential.Account,
			&bundle.Credential.AccountType,
			&bundle.Credential.PasswordHash,
			&bundle.Credential.Status,
			&bundle.Registration.ID,
			&bundle.Registration.AuthID,
			&bundle.Registration.Nickname,
			&bundle.Registration.Status,
			&bundle.Registration.RetryCount,
			&nextRetryAt,
			&bundle.Registration.LastErrorCode,
			&bundle.Registration.ExpiredAt,
		); err != nil {
			return nil, fmt.Errorf("scan recoverable registration: %w", err)
		}
		bundle.Registration.UserID = bundle.Credential.UserID
		if nextRetryAt.Valid {
			value := nextRetryAt.Time
			bundle.Registration.NextRetryAt = &value
		}
		bundles = append(bundles, bundle)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recoverable registrations: %w", err)
	}
	return bundles, nil
}

// MarkRegistrationFailed conditionally marks an expired pre-activation registration failed.
func (r *Repository) MarkRegistrationFailed(ctx context.Context, userID int64) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin registration failure: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(
		opCtx,
		`UPDATE user_registration SET status = ?
		WHERE user_id = ? AND status IN (?, ?) AND expired_at <= UTC_TIMESTAMP(6)`,
		auth.RegistrationFailed,
		userID,
		auth.RegistrationPendingProfile,
		auth.RegistrationProfileInitialized,
	)
	if err != nil {
		return fmt.Errorf("mark registration failed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read failed registration result: %w", err)
	}
	if affected == 0 {
		return nil
	}
	_, err = tx.ExecContext(
		opCtx,
		`UPDATE user_auth SET status = ? WHERE user_id = ? AND status = ?`,
		auth.CredentialFailed,
		userID,
		auth.CredentialPending,
	)
	if err != nil {
		return fmt.Errorf("mark credential failed: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit registration failure: %w", err)
	}
	return nil
}

// DeleteFailedRegistration releases an account only after its profile was cleaned.
func (r *Repository) DeleteFailedRegistration(ctx context.Context, userID int64) error {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin failed registration cleanup: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(
		opCtx,
		`DELETE FROM user_registration WHERE user_id = ? AND status = ?`,
		userID,
		auth.RegistrationFailed,
	)
	if err != nil {
		return fmt.Errorf("delete failed registration: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return fmt.Errorf("failed registration cleanup conflict: user_id=%d", userID)
	}
	_, err = tx.ExecContext(
		opCtx,
		`DELETE FROM user_auth WHERE user_id = ? AND status = ?`,
		userID,
		auth.CredentialFailed,
	)
	if err != nil {
		return fmt.Errorf("delete failed credential: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit failed registration cleanup: %w", err)
	}
	return nil
}

// CreateSession inserts a new session and returns its sequence-generated ID.
func (r *Repository) CreateSession(ctx context.Context, session auth.Session) (int64, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, fmt.Errorf("begin session creation: %w", err)
	}
	defer tx.Rollback()
	sessionID, err := nextID(opCtx, tx, "user_session")
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(
		opCtx,
		`INSERT INTO user_token(
			id, session_id, user_id, access_token_hash, access_expired_at,
			refresh_token_hash, device_id, device_name, expired_at, version,
			last_seen_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, 0, ?, ?, ?)`,
		sessionID,
		sessionID,
		session.UserID,
		session.AccessTokenHash,
		session.AccessExpiresAt.UTC(),
		session.RefreshTokenHash,
		session.DeviceID,
		session.DeviceName,
		session.RefreshExpiresAt.UTC(),
		session.CreatedAt.UTC(),
		session.CreatedAt.UTC(),
		session.CreatedAt.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("insert user session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit session creation: %w", err)
	}
	return sessionID, nil
}

// GetSessionByAccessHash loads a session by its current access token.
func (r *Repository) GetSessionByAccessHash(
	ctx context.Context,
	hash string,
) (auth.Session, auth.CredentialStatus, auth.RegistrationStatus, error) {
	return r.getSession(ctx, "t.access_token_hash = ?", hash)
}

// GetSessionByRefreshHash loads a session by its fixed refresh token.
func (r *Repository) GetSessionByRefreshHash(
	ctx context.Context,
	hash string,
) (auth.Session, auth.CredentialStatus, auth.RegistrationStatus, error) {
	return r.getSession(ctx, "t.refresh_token_hash = ?", hash)
}

func (r *Repository) getSession(
	ctx context.Context,
	predicate string,
	value string,
) (auth.Session, auth.CredentialStatus, auth.RegistrationStatus, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	var session auth.Session
	var credentialStatus auth.CredentialStatus
	var registrationStatus auth.RegistrationStatus
	var lastSeenAt sql.NullTime
	var revokedAt sql.NullTime
	query := `SELECT
			t.session_id, t.user_id, t.access_token_hash, t.access_expired_at,
			t.refresh_token_hash, t.expired_at, COALESCE(t.device_id, ''),
			COALESCE(t.device_name, ''), t.version, t.last_seen_at,
			t.revoked_at, t.created_at, a.status, r.status
		FROM user_token AS t
		JOIN user_auth AS a ON a.user_id = t.user_id
		JOIN user_registration AS r ON r.user_id = t.user_id
		WHERE ` + predicate + `
		LIMIT 1`
	err := r.db.QueryRowContext(opCtx, query, value).Scan(
		&session.ID,
		&session.UserID,
		&session.AccessTokenHash,
		&session.AccessExpiresAt,
		&session.RefreshTokenHash,
		&session.RefreshExpiresAt,
		&session.DeviceID,
		&session.DeviceName,
		&session.Version,
		&lastSeenAt,
		&revokedAt,
		&session.CreatedAt,
		&credentialStatus,
		&registrationStatus,
	)
	if err != nil {
		return auth.Session{}, 0, 0, fmt.Errorf("get session: %w", err)
	}
	if lastSeenAt.Valid {
		value := lastSeenAt.Time
		session.LastSeenAt = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		session.RevokedAt = &value
	}
	return session, credentialStatus, registrationStatus, nil
}

// RotateAccessToken replaces the one current access token by version.
func (r *Repository) RotateAccessToken(
	ctx context.Context,
	sessionID int64,
	version int64,
	hash string,
	expiresAt time.Time,
) (bool, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	now := time.Now().UTC()
	result, err := r.db.ExecContext(
		opCtx,
		`UPDATE user_token
		SET access_token_hash = ?, access_expired_at = ?, version = version + 1, last_seen_at = ?
		WHERE session_id = ? AND version = ? AND revoked_at IS NULL AND expired_at > ?`,
		hash,
		expiresAt.UTC(),
		now,
		sessionID,
		version,
		now,
	)
	if err != nil {
		return false, fmt.Errorf("rotate access token: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read access rotation result: %w", err)
	}
	return affected == 1, nil
}

// RevokeSessionByAccessHash idempotently revokes the current session.
func (r *Repository) RevokeSessionByAccessHash(
	ctx context.Context,
	hash string,
	revokedAt time.Time,
) (auth.Session, bool, error) {
	opCtx, cancel := r.operationContext(ctx)
	defer cancel()
	tx, err := r.db.BeginTx(opCtx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return auth.Session{}, false, fmt.Errorf("begin session revocation: %w", err)
	}
	defer tx.Rollback()
	var session auth.Session
	var revoked sql.NullTime
	err = tx.QueryRowContext(
		opCtx,
		`SELECT session_id, user_id, access_token_hash, access_expired_at,
			refresh_token_hash, expired_at, COALESCE(device_id, ''),
			COALESCE(device_name, ''), version, revoked_at, created_at
		FROM user_token WHERE access_token_hash = ? FOR UPDATE`,
		hash,
	).Scan(
		&session.ID,
		&session.UserID,
		&session.AccessTokenHash,
		&session.AccessExpiresAt,
		&session.RefreshTokenHash,
		&session.RefreshExpiresAt,
		&session.DeviceID,
		&session.DeviceName,
		&session.Version,
		&revoked,
		&session.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Session{}, false, nil
	}
	if err != nil {
		return auth.Session{}, false, fmt.Errorf("find session for revocation: %w", err)
	}
	if revoked.Valid {
		return session, false, nil
	}
	result, err := tx.ExecContext(
		opCtx,
		`UPDATE user_token
		SET revoked_at = ?, version = version + 1, updated_at = ?
		WHERE session_id = ? AND revoked_at IS NULL`,
		revokedAt.UTC(),
		revokedAt.UTC(),
		session.ID,
	)
	if err != nil {
		return auth.Session{}, false, fmt.Errorf("revoke session: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return auth.Session{}, false, fmt.Errorf("session revocation conflict: session_id=%d", session.ID)
	}
	if err := tx.Commit(); err != nil {
		return auth.Session{}, false, fmt.Errorf("commit session revocation: %w", err)
	}
	return session, true, nil
}

func nextID(ctx context.Context, tx *sql.Tx, bizTag string) (int64, error) {
	result, err := tx.ExecContext(
		ctx,
		`UPDATE id_sequence
		SET next_id = LAST_INSERT_ID(next_id + 1), version = version + 1
		WHERE biz_tag = ?`,
		bizTag,
	)
	if err != nil {
		return 0, fmt.Errorf("allocate %s id: %w", bizTag, err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return 0, fmt.Errorf("missing id sequence: %s", bizTag)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT LAST_INSERT_ID()`).Scan(&id); err != nil {
		return 0, fmt.Errorf("read allocated %s id: %w", bizTag, err)
	}
	return id, nil
}

func (r *Repository) operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, r.timeout)
}

func isDuplicate(err error) bool {
	var mysqlErr *mysqlDriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
