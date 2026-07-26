package mysqlrepo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/tigerclub/tigerclub/internal/auth"
)

func TestRepositoryRegistrationAndSessionIntegration(t *testing.T) {
	db := integrationDB(t)
	repository := New(db, 3*time.Second)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	account := fmt.Sprintf("integration-%d@example.com", suffix)
	bundle, err := repository.GetOrCreateRegistration(ctx, auth.NewRegistration{
		AccountType:  auth.AccountTypeEmail,
		Account:      account,
		PasswordHash: "$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE",
		Salt:         "c2FsdHNhbHRzYWx0c2FsdA",
		Nickname:     "集成测试",
		ExpiredAt:    time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("GetOrCreateRegistration() error = %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM user_token WHERE user_id = ?`, bundle.Credential.UserID)
		_, _ = db.Exec(`DELETE FROM user_registration WHERE user_id = ?`, bundle.Credential.UserID)
		_, _ = db.Exec(`DELETE FROM user_auth WHERE user_id = ?`, bundle.Credential.UserID)
	})
	if !bundle.Created || bundle.Credential.UserID <= 0 {
		t.Fatalf("unexpected registration bundle: %+v", bundle)
	}
	duplicate, err := repository.GetOrCreateRegistration(ctx, auth.NewRegistration{
		AccountType:  auth.AccountTypeEmail,
		Account:      account,
		PasswordHash: "different",
		Salt:         "different",
		Nickname:     "different",
		ExpiredAt:    time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("duplicate GetOrCreateRegistration() error = %v", err)
	}
	if duplicate.Created || duplicate.Credential.UserID != bundle.Credential.UserID {
		t.Fatalf("duplicate registration created another user: %+v", duplicate)
	}
	if err := repository.AdvanceRegistration(
		ctx,
		bundle.Credential.UserID,
		auth.RegistrationPendingProfile,
		auth.RegistrationProfileInitialized,
	); err != nil {
		t.Fatalf("AdvanceRegistration() error = %v", err)
	}
	if err := repository.ActivateCredential(ctx, bundle.Credential.UserID); err != nil {
		t.Fatalf("ActivateCredential() error = %v", err)
	}
	if err := repository.CompleteRegistration(ctx, bundle.Credential.UserID); err != nil {
		t.Fatalf("CompleteRegistration() error = %v", err)
	}
	now := time.Now().UTC()
	sessionID, err := repository.CreateSession(ctx, auth.Session{
		UserID:           bundle.Credential.UserID,
		AccessTokenHash:  fmt.Sprintf("%064x", suffix),
		AccessExpiresAt:  now.Add(15 * time.Minute),
		RefreshTokenHash: fmt.Sprintf("%064x", suffix+1),
		RefreshExpiresAt: now.Add(24 * time.Hour),
		DeviceID:         "integration-device",
		DeviceName:       "集成测试设备",
		CreatedAt:        now,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session, credentialStatus, registrationStatus, err := repository.GetSessionByAccessHash(
		ctx,
		fmt.Sprintf("%064x", suffix),
	)
	if err != nil {
		t.Fatalf("GetSessionByAccessHash() error = %v", err)
	}
	if session.ID != sessionID ||
		credentialStatus != auth.CredentialActive ||
		registrationStatus != auth.RegistrationCompleted {
		t.Fatalf(
			"unexpected session=%+v credential=%d registration=%d",
			session,
			credentialStatus,
			registrationStatus,
		)
	}
	newAccessHash := fmt.Sprintf("%064x", suffix+2)
	updated, err := repository.RotateAccessToken(
		ctx,
		sessionID,
		session.Version,
		newAccessHash,
		now.Add(20*time.Minute),
	)
	if err != nil || !updated {
		t.Fatalf("RotateAccessToken() updated=%v err=%v", updated, err)
	}
	if _, _, _, err := repository.GetSessionByAccessHash(
		ctx,
		fmt.Sprintf("%064x", suffix),
	); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("old access hash error = %v", err)
	}
	revokedSession, revoked, err := repository.RevokeSessionByAccessHash(
		ctx,
		newAccessHash,
		time.Now().UTC(),
	)
	if err != nil || !revoked || revokedSession.ID != sessionID {
		t.Fatalf("RevokeSessionByAccessHash() session=%+v revoked=%v err=%v", revokedSession, revoked, err)
	}
	_, revokedAgain, err := repository.RevokeSessionByAccessHash(ctx, newAccessHash, time.Now().UTC())
	if err != nil || revokedAgain {
		t.Fatalf("idempotent revoke revoked=%v err=%v", revokedAgain, err)
	}
}

func TestGetOrCreateRegistrationRollsBackAllocatedIDs(t *testing.T) {
	db := integrationDB(t)
	repository := New(db, 3*time.Second)
	ctx := context.Background()
	before := readSequences(t, db)

	_, err := repository.GetOrCreateRegistration(ctx, auth.NewRegistration{
		AccountType:  auth.AccountTypeEmail,
		Account:      strings.Repeat("a", 129),
		PasswordHash: "rollback-test",
		Salt:         "rollback-test",
		Nickname:     "回滚测试",
		ExpiredAt:    time.Now().UTC().Add(time.Hour),
	})
	if err == nil {
		t.Fatal("oversized account unexpectedly succeeded")
	}
	after := readSequences(t, db)
	for key, value := range before {
		if after[key] != value {
			t.Fatalf("sequence %s was not rolled back: before=%d after=%d", key, value, after[key])
		}
	}
}

func readSequences(t *testing.T, db *sql.DB) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`
		SELECT biz_tag, next_id
		FROM id_sequence
		WHERE biz_tag IN ('user', 'user_auth', 'user_registration')
	`)
	if err != nil {
		t.Fatalf("read sequences: %v", err)
	}
	defer rows.Close()
	result := make(map[string]int64)
	for rows.Next() {
		var key string
		var value int64
		if err := rows.Scan(&key, &value); err != nil {
			t.Fatalf("scan sequence: %v", err)
		}
		result[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sequences: %v", err)
	}
	return result
}

func integrationDB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TIGERCLUB_INTEGRATION") != "1" {
		t.Skip("set TIGERCLUB_INTEGRATION=1 to run MySQL integration tests")
	}
	dsn := os.Getenv("TIGERCLUB_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = "tiger:tiger@tcp(127.0.0.1:3306)/tigerclub?parseTime=true&charset=utf8mb4&loc=Local"
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("database unavailable: %v", err)
	}
	return db
}
