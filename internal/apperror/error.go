// Package apperror defines stable business errors shared by application layers.
package apperror

import (
	"errors"
	"fmt"
	"time"
)

const (
	CodeInvalidArgument       = "AUTH_INVALID_ARGUMENT"
	CodeAccountExists         = "AUTH_ACCOUNT_EXISTS"
	CodeInvalidCredentials    = "AUTH_INVALID_CREDENTIALS"
	CodeAccountCooldown       = "AUTH_ACCOUNT_COOLDOWN"
	CodeSessionInvalid        = "AUTH_SESSION_INVALID"
	CodeRefreshInvalid        = "AUTH_REFRESH_INVALID"
	CodeRefreshConflict       = "AUTH_REFRESH_CONFLICT"
	CodeRegistrationPending   = "AUTH_REGISTRATION_PENDING"
	CodeDependencyUnavailable = "DEPENDENCY_UNAVAILABLE"
	CodeRateLimited           = "RATE_LIMITED"
	CodeNotFound              = "RESOURCE_NOT_FOUND"
	CodeInternal              = "INTERNAL_ERROR"
)

// Error is a stable application error with an optional retry hint.
type Error struct {
	Code       string
	Message    string
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Code + ": " + e.Message
	}
	return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
}

func (e *Error) Unwrap() error {
	return e.Err
}

// New creates an application error without an underlying cause.
func New(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Wrap adds a stable application error around an infrastructure error.
func Wrap(code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

// WithRetry creates an application error with a retry delay.
func WithRetry(code, message string, retryAfter time.Duration) *Error {
	return &Error{Code: code, Message: message, RetryAfter: retryAfter}
}

// As returns an application error if err contains one.
func As(err error) (*Error, bool) {
	var target *Error
	ok := errors.As(err, &target)
	return target, ok
}

// IsCode reports whether err contains the requested stable code.
func IsCode(err error, code string) bool {
	target, ok := As(err)
	return ok && target.Code == code
}
