// Package rediscache stores derived Auth session and failure state in Redis.
package rediscache

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/tigerclub/tigerclub/internal/auth"
)

// Cache implements Auth session cache and account failure limiting.
type Cache struct {
	client       *redis.Client
	timeout      time.Duration
	hmacSecret   []byte
	freeFailures int
	cooldowns    []time.Duration
	failureTTL   time.Duration
}

// New creates an Auth Redis adapter.
func New(
	client *redis.Client,
	timeout time.Duration,
	hmacSecret string,
	freeFailures int,
	cooldowns []time.Duration,
	failureTTL time.Duration,
) *Cache {
	return &Cache{
		client:       client,
		timeout:      timeout,
		hmacSecret:   []byte(hmacSecret),
		freeFailures: freeFailures,
		cooldowns:    append([]time.Duration(nil), cooldowns...),
		failureTTL:   failureTTL,
	}
}

type cachedIdentity struct {
	UserID          int64 `json:"user_id"`
	SessionID       int64 `json:"session_id"`
	AccessExpiresAt int64 `json:"access_expires_at_unix_ms"`
}

// GetAccess reads a cached access-token identity.
func (c *Cache) GetAccess(ctx context.Context, hash string) (auth.SessionIdentity, bool, error) {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	value, err := c.client.Get(opCtx, accessKey(hash)).Bytes()
	if err == redis.Nil {
		return auth.SessionIdentity{}, false, nil
	}
	if err != nil {
		return auth.SessionIdentity{}, false, fmt.Errorf("get access cache: %w", err)
	}
	var cached cachedIdentity
	if err := json.Unmarshal(value, &cached); err != nil {
		_ = c.client.Del(opCtx, accessKey(hash)).Err()
		return auth.SessionIdentity{}, false, fmt.Errorf("decode access cache: %w", err)
	}
	return auth.SessionIdentity{
		UserID:          cached.UserID,
		SessionID:       cached.SessionID,
		AccessExpiresAt: time.UnixMilli(cached.AccessExpiresAt).UTC(),
	}, true, nil
}

// SetAccess writes a cached access-token identity.
func (c *Cache) SetAccess(
	ctx context.Context,
	hash string,
	identity auth.SessionIdentity,
	ttl time.Duration,
) error {
	if ttl <= 0 {
		return nil
	}
	value, err := json.Marshal(cachedIdentity{
		UserID:          identity.UserID,
		SessionID:       identity.SessionID,
		AccessExpiresAt: identity.AccessExpiresAt.UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("encode access cache: %w", err)
	}
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.client.Set(opCtx, accessKey(hash), value, ttl).Err(); err != nil {
		return fmt.Errorf("set access cache: %w", err)
	}
	return nil
}

// DeleteAccess removes one access-token cache entry.
func (c *Cache) DeleteAccess(ctx context.Context, hash string) error {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.client.Del(opCtx, accessKey(hash)).Err(); err != nil {
		return fmt.Errorf("delete access cache: %w", err)
	}
	return nil
}

// SetRefresh caches a refresh-token to session mapping.
func (c *Cache) SetRefresh(
	ctx context.Context,
	hash string,
	identity auth.SessionIdentity,
	ttl time.Duration,
) error {
	if ttl <= 0 {
		return nil
	}
	value, err := json.Marshal(cachedIdentity{
		UserID:          identity.UserID,
		SessionID:       identity.SessionID,
		AccessExpiresAt: identity.AccessExpiresAt.UnixMilli(),
	})
	if err != nil {
		return fmt.Errorf("encode refresh cache: %w", err)
	}
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.client.Set(opCtx, refreshKey(hash), value, ttl).Err(); err != nil {
		return fmt.Errorf("set refresh cache: %w", err)
	}
	return nil
}

// DeleteRefresh removes one refresh-token cache entry.
func (c *Cache) DeleteRefresh(ctx context.Context, hash string) error {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.client.Del(opCtx, refreshKey(hash)).Err(); err != nil {
		return fmt.Errorf("delete refresh cache: %w", err)
	}
	return nil
}

// Check returns the remaining account cooldown.
func (c *Cache) Check(ctx context.Context, accountKey string) (time.Duration, error) {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	value, err := c.client.HGet(opCtx, c.failureKey(accountKey), "locked_until").Result()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read login cooldown: %w", err)
	}
	untilMillis, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		_ = c.client.Del(opCtx, c.failureKey(accountKey)).Err()
		return 0, fmt.Errorf("decode login cooldown: %w", err)
	}
	remaining := time.Until(time.UnixMilli(untilMillis))
	if remaining <= 0 {
		return 0, nil
	}
	return remaining, nil
}

// RecordFailure atomically increments failures and applies progressive cooldown.
func (c *Cache) RecordFailure(ctx context.Context, accountKey string) (time.Duration, error) {
	cooldownMillis := make([]any, 0, len(c.cooldowns)+4)
	cooldownMillis = append(
		cooldownMillis,
		c.freeFailures,
		time.Now().UTC().UnixMilli(),
		c.failureTTL.Milliseconds(),
		len(c.cooldowns),
	)
	for _, value := range c.cooldowns {
		cooldownMillis = append(cooldownMillis, value.Milliseconds())
	}
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	result, err := recordFailureScript.Run(
		opCtx,
		c.client,
		[]string{c.failureKey(accountKey)},
		cooldownMillis...,
	).Int64()
	if err != nil {
		return 0, fmt.Errorf("record login failure: %w", err)
	}
	return time.Duration(result) * time.Millisecond, nil
}

// Reset clears account failures after successful authentication.
func (c *Cache) Reset(ctx context.Context, accountKey string) error {
	opCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.client.Del(opCtx, c.failureKey(accountKey)).Err(); err != nil {
		return fmt.Errorf("reset login failures: %w", err)
	}
	return nil
}

func (c *Cache) failureKey(accountKey string) string {
	mac := hmac.New(sha256.New, c.hmacSecret)
	_, _ = mac.Write([]byte(accountKey))
	return "auth:login-fail:v1:" + hex.EncodeToString(mac.Sum(nil))
}

func accessKey(hash string) string {
	return "auth:access:v1:" + hash
}

func refreshKey(hash string) string {
	return "auth:refresh:v1:" + hash
}

var recordFailureScript = redis.NewScript(`
local failures = redis.call('HINCRBY', KEYS[1], 'failures', 1)
local free_failures = tonumber(ARGV[1])
local now_ms = tonumber(ARGV[2])
local ttl_ms = tonumber(ARGV[3])
local cooldown_count = tonumber(ARGV[4])
local cooldown_ms = 0

if failures > free_failures and cooldown_count > 0 then
  local index = failures - free_failures
  if index > cooldown_count then
    index = cooldown_count
  end
  cooldown_ms = tonumber(ARGV[4 + index])
  redis.call('HSET', KEYS[1], 'locked_until', now_ms + cooldown_ms)
end

redis.call('PEXPIRE', KEYS[1], ttl_ms)
return cooldown_ms
`)
