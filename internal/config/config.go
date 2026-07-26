package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ServiceName          string
	HTTPAddr             string
	GRPCAddr             string
	AuthGRPCAddr         string
	UserGRPCAddr         string
	MySQLDSN             string
	RedisAddr            string
	RedisPassword        string
	KafkaBrokers         []string
	ElasticsearchAddr    string
	MinIOEndpoint        string
	RPCTimeout           time.Duration
	DatabaseTimeout      time.Duration
	RedisTimeout         time.Duration
	ShutdownTimeout      time.Duration
	AccessTokenTTL       time.Duration
	RefreshTokenTTL      time.Duration
	TokenBytes           int
	AuthHMACSecret       string
	ArgonMemoryKiB       uint32
	ArgonIterations      uint32
	ArgonParallelism     uint8
	ArgonSaltLength      uint32
	ArgonKeyLength       uint32
	ArgonMaxConcurrent   int
	PasswordMinChars     int
	PasswordMaxChars     int
	PasswordMaxBytes     int
	RegistrationTTL      time.Duration
	LoginFreeFailures    int
	LoginCooldowns       []time.Duration
	LoginFailureTTL      time.Duration
	GatewayLoginLimit    int
	GatewayRegisterLimit int
	GatewayRateWindow    time.Duration
	MaxRequestBodyBytes  int64
	TrustedProxyCIDRs    []string
}

func Load() Config {
	return Config{
		ServiceName:          getenv("SERVICE_NAME", "gateway"),
		HTTPAddr:             ":" + getenv("HTTP_PORT", "8080"),
		GRPCAddr:             ":" + getenv("GRPC_PORT", "9080"),
		AuthGRPCAddr:         getenv("AUTH_GRPC_ADDR", "127.0.0.1:9081"),
		UserGRPCAddr:         getenv("USER_GRPC_ADDR", "127.0.0.1:9082"),
		MySQLDSN:             getenv("MYSQL_DSN", "tiger:tiger@tcp(127.0.0.1:3306)/tigerclub?parseTime=true&charset=utf8mb4&loc=Local"),
		RedisAddr:            getenv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:        getenv("REDIS_PASSWORD", ""),
		KafkaBrokers:         split(getenv("KAFKA_BROKERS", "127.0.0.1:9092")),
		ElasticsearchAddr:    getenv("ELASTICSEARCH_ADDR", "http://127.0.0.1:9200"),
		MinIOEndpoint:        getenv("MINIO_ENDPOINT", "127.0.0.1:9000"),
		RPCTimeout:           getenvDuration("RPC_TIMEOUT", 2*time.Second),
		DatabaseTimeout:      getenvDuration("DATABASE_TIMEOUT", 2*time.Second),
		RedisTimeout:         getenvDuration("REDIS_TIMEOUT", 500*time.Millisecond),
		ShutdownTimeout:      time.Duration(getenvInt("SHUTDOWN_TIMEOUT_SECONDS", 10)) * time.Second,
		AccessTokenTTL:       getenvDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:      getenvDuration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
		TokenBytes:           getenvInt("TOKEN_RANDOM_BYTES", 32),
		AuthHMACSecret:       getenv("AUTH_HMAC_SECRET", "tigerclub-local-auth-hmac-change-me"),
		ArgonMemoryKiB:       uint32(getenvInt("ARGON2_MEMORY_KIB", 19*1024)),
		ArgonIterations:      uint32(getenvInt("ARGON2_ITERATIONS", 2)),
		ArgonParallelism:     uint8(getenvInt("ARGON2_PARALLELISM", 1)),
		ArgonSaltLength:      uint32(getenvInt("ARGON2_SALT_LENGTH", 16)),
		ArgonKeyLength:       uint32(getenvInt("ARGON2_KEY_LENGTH", 32)),
		ArgonMaxConcurrent:   getenvInt("ARGON2_MAX_CONCURRENT", 4),
		PasswordMinChars:     getenvInt("PASSWORD_MIN_CHARS", 15),
		PasswordMaxChars:     getenvInt("PASSWORD_MAX_CHARS", 128),
		PasswordMaxBytes:     getenvInt("PASSWORD_MAX_BYTES", 512),
		RegistrationTTL:      getenvDuration("REGISTRATION_TTL", 24*time.Hour),
		LoginFreeFailures:    getenvInt("LOGIN_FREE_FAILURES", 5),
		LoginCooldowns:       splitDurations(getenv("LOGIN_COOLDOWNS", "30s,2m,5m,15m")),
		LoginFailureTTL:      getenvDuration("LOGIN_FAILURE_TTL", 30*time.Minute),
		GatewayLoginLimit:    getenvInt("GATEWAY_LOGIN_LIMIT", 20),
		GatewayRegisterLimit: getenvInt("GATEWAY_REGISTER_LIMIT", 5),
		GatewayRateWindow:    getenvDuration("GATEWAY_RATE_WINDOW", time.Minute),
		MaxRequestBodyBytes:  int64(getenvInt("MAX_REQUEST_BODY_BYTES", 32*1024)),
		TrustedProxyCIDRs:    split(getenv("TRUSTED_PROXY_CIDRS", "")),
	}
}

func getenv(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func getenvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func split(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func splitDurations(value string) []time.Duration {
	parts := split(value)
	out := make([]time.Duration, 0, len(parts))
	for _, part := range parts {
		parsed, err := time.ParseDuration(part)
		if err == nil && parsed > 0 {
			out = append(out, parsed)
		}
	}
	if len(out) == 0 {
		return []time.Duration{30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute}
	}
	return out
}
