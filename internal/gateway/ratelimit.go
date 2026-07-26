// Package gateway implements the public HTTP authentication boundary.
package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimiter enforces IP-scoped public endpoint limits.
type RateLimiter struct {
	client  *redis.Client
	timeout time.Duration
	secret  []byte
}

// NewRateLimiter creates a Gateway Redis limiter.
func NewRateLimiter(client *redis.Client, timeout time.Duration, secret string) *RateLimiter {
	return &RateLimiter{client: client, timeout: timeout, secret: []byte(secret)}
}

// Allow atomically increments a fixed-window counter.
func (l *RateLimiter) Allow(
	ctx context.Context,
	ip string,
	route string,
	limit int,
	window time.Duration,
) (bool, time.Duration, error) {
	if limit < 1 || window <= 0 {
		return false, 0, fmt.Errorf("invalid rate limit policy")
	}
	mac := hmac.New(sha256.New, l.secret)
	_, _ = mac.Write([]byte(ip))
	key := "gateway:rate:auth:v1:" + hex.EncodeToString(mac.Sum(nil)) + ":" + route
	opCtx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	result, err := fixedWindowScript.Run(
		opCtx,
		l.client,
		[]string{key},
		limit,
		window.Milliseconds(),
	).Int64()
	if err != nil {
		return false, 0, fmt.Errorf("apply gateway rate limit: %w", err)
	}
	return result <= int64(limit), window, nil
}

var fixedWindowScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
return count
`)
