// Package mysqlrepo persists User-owned profile state in MySQL.
package mysqlrepo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/tigerclub/tigerclub/internal/apperror"
	"github.com/tigerclub/tigerclub/internal/user"
)

// Repository is the MySQL implementation of user.Repository.
type Repository struct {
	db      *sql.DB
	timeout time.Duration
}

// New creates a User repository.
func New(db *sql.DB, timeout time.Duration) *Repository {
	return &Repository{db: db, timeout: timeout}
}

// Initialize idempotently creates a pending user profile.
func (r *Repository) Initialize(ctx context.Context, userID int64, nickname string) error {
	opCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	_, err := r.db.ExecContext(
		opCtx,
		`INSERT INTO user_profile(id, nickname, status)
		VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE id = id`,
		userID,
		nickname,
		user.ProfilePendingRegistration,
	)
	if err != nil {
		return fmt.Errorf("insert pending user profile: %w", err)
	}
	var existingNickname string
	var status user.ProfileStatus
	err = r.db.QueryRowContext(
		opCtx,
		`SELECT nickname, status FROM user_profile WHERE id = ?`,
		userID,
	).Scan(&existingNickname, &status)
	if err != nil {
		return fmt.Errorf("read initialized user profile: %w", err)
	}
	if existingNickname != nickname {
		return apperror.New(apperror.CodeInvalidArgument, "重复初始化的昵称不一致")
	}
	if status != user.ProfilePendingRegistration && status != user.ProfileActive {
		return apperror.New(apperror.CodeInvalidArgument, "用户资料状态不允许初始化")
	}
	return nil
}

// Activate idempotently activates a pending profile.
func (r *Repository) Activate(ctx context.Context, userID int64) error {
	opCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	result, err := r.db.ExecContext(
		opCtx,
		`UPDATE user_profile SET status = ?
		WHERE id = ? AND status = ?`,
		user.ProfileActive,
		userID,
		user.ProfilePendingRegistration,
	)
	if err != nil {
		return fmt.Errorf("activate user profile: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read profile activation result: %w", err)
	}
	if affected == 1 {
		return nil
	}
	var status user.ProfileStatus
	err = r.db.QueryRowContext(
		opCtx,
		`SELECT status FROM user_profile WHERE id = ?`,
		userID,
	).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.New(apperror.CodeNotFound, "用户资料不存在")
	}
	if err != nil {
		return fmt.Errorf("read user profile status: %w", err)
	}
	if status == user.ProfileActive {
		return nil
	}
	return apperror.New(apperror.CodeInvalidArgument, "用户资料状态不允许激活")
}

// DeletePending conditionally removes a pending profile.
func (r *Repository) DeletePending(ctx context.Context, userID int64) (bool, error) {
	opCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	result, err := r.db.ExecContext(
		opCtx,
		`DELETE FROM user_profile WHERE id = ? AND status = ?`,
		userID,
		user.ProfilePendingRegistration,
	)
	if err != nil {
		return false, fmt.Errorf("delete pending profile: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read pending profile deletion result: %w", err)
	}
	return affected == 1, nil
}

// GetSummary returns only active profile data.
func (r *Repository) GetSummary(ctx context.Context, userID int64) (user.Summary, error) {
	opCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var summary user.Summary
	err := r.db.QueryRowContext(
		opCtx,
		`SELECT id, nickname, COALESCE(avatar_url, ''), credit_score
		FROM user_profile
		WHERE id = ? AND status = ?`,
		userID,
		user.ProfileActive,
	).Scan(
		&summary.UserID,
		&summary.Nickname,
		&summary.AvatarURL,
		&summary.CreditScore,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return user.Summary{}, apperror.New(apperror.CodeNotFound, "用户资料不存在")
	}
	if err != nil {
		return user.Summary{}, fmt.Errorf("query user summary: %w", err)
	}
	return summary, nil
}
