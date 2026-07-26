package observability

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestMetricsWritePrometheus(t *testing.T) {
	metrics := NewMetrics("auth")
	metrics.ObserveOperation("grpc", "/tigerclub.v1.AuthService/Login", "OK", 25*time.Millisecond)
	metrics.IncrementEvent("auth_cache", "access_hit")
	metrics.AddInflight("argon2id", 1)

	var output bytes.Buffer
	metrics.WritePrometheus(&output, time.Now().Add(-time.Second))
	text := output.String()
	for _, expected := range []string{
		`tigerclub_service_up{service="auth"} 1`,
		`kind="grpc",operation="/tigerclub.v1.authservice/login",outcome="ok"`,
		`kind="auth_cache",event="access_hit"`,
		`kind="argon2id"} 1`,
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("metrics output missing %q:\n%s", expected, text)
		}
	}
}
