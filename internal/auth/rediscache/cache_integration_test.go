package rediscache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/tigerclub/tigerclub/internal/auth"
)

func TestCacheAndFailureLimiterIntegration(t *testing.T) {
	if os.Getenv("TIGERCLUB_INTEGRATION") != "1" {
		t.Skip("set TIGERCLUB_INTEGRATION=1 to run Redis integration tests")
	}
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	cache := New(
		client,
		time.Second,
		"integration-hmac-secret",
		1,
		[]time.Duration{50 * time.Millisecond, 100 * time.Millisecond},
		time.Minute,
	)
	hash := auth.TokenHash("integration-access-token-" + time.Now().String())
	identity := auth.SessionIdentity{
		UserID:          1001,
		SessionID:       2001,
		AccessExpiresAt: time.Now().UTC().Add(time.Minute),
	}
	if err := cache.SetAccess(ctx, hash, identity, time.Minute); err != nil {
		t.Fatalf("SetAccess() error = %v", err)
	}
	t.Cleanup(func() { _ = cache.DeleteAccess(ctx, hash) })
	got, hit, err := cache.GetAccess(ctx, hash)
	if err != nil || !hit || got.UserID != identity.UserID || got.SessionID != identity.SessionID {
		t.Fatalf("GetAccess() got=%+v hit=%v err=%v", got, hit, err)
	}
	if err := cache.DeleteAccess(ctx, hash); err != nil {
		t.Fatalf("DeleteAccess() error = %v", err)
	}
	if _, hit, err := cache.GetAccess(ctx, hash); err != nil || hit {
		t.Fatalf("deleted cache hit=%v err=%v", hit, err)
	}

	accountKey := "1:integration-" + time.Now().String()
	if cooldown, err := cache.RecordFailure(ctx, accountKey); err != nil || cooldown != 0 {
		t.Fatalf("first RecordFailure() cooldown=%v err=%v", cooldown, err)
	}
	cooldown, err := cache.RecordFailure(ctx, accountKey)
	if err != nil || cooldown != 50*time.Millisecond {
		t.Fatalf("second RecordFailure() cooldown=%v err=%v", cooldown, err)
	}
	remaining, err := cache.Check(ctx, accountKey)
	if err != nil || remaining <= 0 {
		t.Fatalf("Check() remaining=%v err=%v", remaining, err)
	}
	if err := cache.Reset(ctx, accountKey); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if remaining, err := cache.Check(ctx, accountKey); err != nil || remaining != 0 {
		t.Fatalf("Check(after reset) remaining=%v err=%v", remaining, err)
	}
}
