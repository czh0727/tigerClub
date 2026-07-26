package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"

	"github.com/tigerclub/tigerclub/internal/apperror"
	"github.com/tigerclub/tigerclub/internal/observability"
)

// PasswordParams controls Argon2id and input limits.
type PasswordParams struct {
	MemoryKiB     uint32
	Iterations    uint32
	Parallelism   uint8
	SaltLength    uint32
	KeyLength     uint32
	MaxConcurrent int
	MinChars      int
	MaxChars      int
	MaxBytes      int
}

// PasswordHasher hashes and verifies passwords with bounded concurrency.
type PasswordHasher struct {
	params  PasswordParams
	slots   chan struct{}
	metrics *observability.Metrics
}

// SetMetrics attaches bounded Argon2id timing and concurrency metrics.
func (h *PasswordHasher) SetMetrics(metrics *observability.Metrics) {
	h.metrics = metrics
}

// NewPasswordHasher validates parameters and creates a bounded Argon2id hasher.
func NewPasswordHasher(params PasswordParams) (*PasswordHasher, error) {
	if params.MemoryKiB == 0 || params.Iterations == 0 || params.Parallelism == 0 ||
		params.SaltLength < 16 || params.KeyLength < 16 || params.MaxConcurrent < 1 ||
		params.MinChars < 1 || params.MaxChars < params.MinChars || params.MaxBytes < params.MaxChars {
		return nil, fmt.Errorf("invalid Argon2id password parameters")
	}
	return &PasswordHasher{params: params, slots: make(chan struct{}, params.MaxConcurrent)}, nil
}

// NormalizeAndValidatePassword applies NFC and enforces the agreed password policy.
func (h *PasswordHasher) NormalizeAndValidatePassword(password string) (string, error) {
	if !utf8.ValidString(password) {
		return "", apperror.New(apperror.CodeInvalidArgument, "密码必须是有效的 Unicode 文本")
	}
	password = norm.NFC.String(password)
	count := utf8.RuneCountInString(password)
	if count < h.params.MinChars || count > h.params.MaxChars || len(password) > h.params.MaxBytes {
		return "", apperror.New(
			apperror.CodeInvalidArgument,
			fmt.Sprintf("密码长度必须为 %d 到 %d 个字符", h.params.MinChars, h.params.MaxChars),
		)
	}
	if isWeakPassword(password) {
		return "", apperror.New(apperror.CodeInvalidArgument, "密码过于常见，请使用更长且不易猜测的口令")
	}
	return password, nil
}

// Hash produces a PHC-formatted Argon2id hash and returns the encoded salt.
func (h *PasswordHasher) Hash(ctx context.Context, password string) (string, string, error) {
	start := time.Now()
	if err := h.acquire(ctx); err != nil {
		h.metrics.ObserveOperation("argon2id", "hash", "rejected", time.Since(start))
		return "", "", err
	}
	defer func() {
		h.release()
		h.metrics.ObserveOperation("argon2id", "hash", "ok", time.Since(start))
	}()

	salt := make([]byte, h.params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey(
		[]byte(password),
		salt,
		h.params.Iterations,
		h.params.MemoryKiB,
		h.params.Parallelism,
		h.params.KeyLength,
	)
	saltEncoded := base64.RawStdEncoding.EncodeToString(salt)
	hashEncoded := base64.RawStdEncoding.EncodeToString(key)
	phc := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		h.params.MemoryKiB,
		h.params.Iterations,
		h.params.Parallelism,
		saltEncoded,
		hashEncoded,
	)
	return phc, saltEncoded, nil
}

// Verify compares a password to a PHC hash and reports whether parameters need upgrading.
func (h *PasswordHasher) Verify(ctx context.Context, password, encodedHash string) (bool, bool, error) {
	start := time.Now()
	params, salt, expected, err := parsePHC(encodedHash)
	if err != nil {
		h.metrics.ObserveOperation("argon2id", "verify", "invalid_hash", time.Since(start))
		return false, false, fmt.Errorf("parse password hash: %w", err)
	}
	if err := h.acquire(ctx); err != nil {
		h.metrics.ObserveOperation("argon2id", "verify", "rejected", time.Since(start))
		return false, false, err
	}
	actual := argon2.IDKey(
		[]byte(password),
		salt,
		params.Iterations,
		params.MemoryKiB,
		params.Parallelism,
		uint32(len(expected)),
	)
	h.release()
	outcome := "mismatch"
	match := subtle.ConstantTimeCompare(actual, expected) == 1
	if match {
		outcome = "match"
	}
	h.metrics.ObserveOperation("argon2id", "verify", outcome, time.Since(start))
	needsUpgrade := params.MemoryKiB != h.params.MemoryKiB ||
		params.Iterations != h.params.Iterations ||
		params.Parallelism != h.params.Parallelism ||
		uint32(len(salt)) != h.params.SaltLength ||
		uint32(len(expected)) != h.params.KeyLength
	return match, needsUpgrade, nil
}

func (h *PasswordHasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		h.metrics.AddInflight("argon2id", 1)
		return nil
	case <-ctx.Done():
		return apperror.Wrap(apperror.CodeDependencyUnavailable, "密码校验暂时不可用", ctx.Err())
	}
}

func (h *PasswordHasher) release() {
	<-h.slots
	h.metrics.AddInflight("argon2id", -1)
}

func parsePHC(encoded string) (PasswordParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return PasswordParams{}, nil, nil, fmt.Errorf("unsupported password hash format")
	}
	versionParts := strings.Split(parts[2], "=")
	if len(versionParts) != 2 {
		return PasswordParams{}, nil, nil, fmt.Errorf("missing version")
	}
	version, err := strconv.Atoi(versionParts[1])
	if err != nil || version != argon2.Version {
		return PasswordParams{}, nil, nil, fmt.Errorf("unsupported Argon2 version")
	}
	var params PasswordParams
	for _, item := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(item, "=", 2)
		if len(pair) != 2 {
			return PasswordParams{}, nil, nil, fmt.Errorf("invalid Argon2 parameter")
		}
		value, parseErr := strconv.ParseUint(pair[1], 10, 32)
		if parseErr != nil {
			return PasswordParams{}, nil, nil, fmt.Errorf("invalid Argon2 parameter: %w", parseErr)
		}
		switch pair[0] {
		case "m":
			params.MemoryKiB = uint32(value)
		case "t":
			params.Iterations = uint32(value)
		case "p":
			params.Parallelism = uint8(value)
		default:
			return PasswordParams{}, nil, nil, fmt.Errorf("unknown Argon2 parameter")
		}
	}
	if params.MemoryKiB == 0 || params.Iterations == 0 || params.Parallelism == 0 {
		return PasswordParams{}, nil, nil, fmt.Errorf("incomplete Argon2 parameters")
	}
	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) < 16 {
		return PasswordParams{}, nil, nil, fmt.Errorf("invalid password salt")
	}
	hash, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(hash) < 16 {
		return PasswordParams{}, nil, nil, fmt.Errorf("invalid password hash")
	}
	return params, salt, hash, nil
}

func isWeakPassword(password string) bool {
	_, exists := weakPasswords[strings.ToLower(password)]
	return exists
}

var weakPasswords = map[string]struct{}{
	"123456789012345":   {},
	"passwordpassword":  {},
	"qwertyuiop123456":  {},
	"tigerclub123456":   {},
	"letmeinletmein123": {},
}
