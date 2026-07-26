// Package user implements User-owned profile operations.
package user

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/tigerclub/tigerclub/internal/apperror"
)

// ProfileStatus is the lifecycle of a user profile.
type ProfileStatus int8

const (
	ProfilePendingRegistration ProfileStatus = 0
	ProfileActive              ProfileStatus = 1
	ProfileDisabled            ProfileStatus = 2
)

// Summary is the user information safe to aggregate after login.
type Summary struct {
	UserID      int64
	Nickname    string
	AvatarURL   string
	CreditScore int32
}

// Repository owns user_profile writes.
type Repository interface {
	Initialize(context.Context, int64, string) error
	Activate(context.Context, int64) error
	DeletePending(context.Context, int64) (bool, error)
	GetSummary(context.Context, int64) (Summary, error)
}

// Service coordinates User profile use cases.
type Service struct {
	repository Repository
}

// NewService creates a User application service.
func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

// InitializeProfile idempotently creates a pending profile.
func (s *Service) InitializeProfile(ctx context.Context, userID int64, nickname string) error {
	if userID <= 0 {
		return apperror.New(apperror.CodeInvalidArgument, "user_id 必须为正数")
	}
	count := utf8.RuneCountInString(nickname)
	if !utf8.ValidString(nickname) || count < 1 || count > 64 {
		return apperror.New(apperror.CodeInvalidArgument, "昵称长度必须为 1 到 64 个字符")
	}
	if err := s.repository.Initialize(ctx, userID, nickname); err != nil {
		return fmt.Errorf("initialize user profile: %w", err)
	}
	return nil
}

// ActivateProfile idempotently activates a pending profile.
func (s *Service) ActivateProfile(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return apperror.New(apperror.CodeInvalidArgument, "user_id 必须为正数")
	}
	if err := s.repository.Activate(ctx, userID); err != nil {
		return fmt.Errorf("activate user profile: %w", err)
	}
	return nil
}

// DeletePendingProfile deletes only a profile still pending registration.
func (s *Service) DeletePendingProfile(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, apperror.New(apperror.CodeInvalidArgument, "user_id 必须为正数")
	}
	deleted, err := s.repository.DeletePending(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("delete pending user profile: %w", err)
	}
	return deleted, nil
}

// GetUserSummary reads an active profile.
func (s *Service) GetUserSummary(ctx context.Context, userID int64) (Summary, error) {
	if userID <= 0 {
		return Summary{}, apperror.New(apperror.CodeInvalidArgument, "user_id 必须为正数")
	}
	summary, err := s.repository.GetSummary(ctx, userID)
	if err != nil {
		return Summary{}, fmt.Errorf("get user summary: %w", err)
	}
	return summary, nil
}
