package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ServiceName       string
	HTTPAddr          string
	MySQLDSN          string
	RedisAddr         string
	RedisPassword     string
	KafkaBrokers      []string
	ElasticsearchAddr string
	MinIOEndpoint     string
	ShutdownTimeout   time.Duration
}

func Load() Config {
	return Config{
		ServiceName:       getenv("SERVICE_NAME", "gateway"),
		HTTPAddr:          ":" + getenv("HTTP_PORT", "8080"),
		MySQLDSN:          getenv("MYSQL_DSN", "tiger:tiger@tcp(127.0.0.1:3306)/tigerclub?parseTime=true&charset=utf8mb4&loc=Local"),
		RedisAddr:         getenv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:     getenv("REDIS_PASSWORD", ""),
		KafkaBrokers:      split(getenv("KAFKA_BROKERS", "127.0.0.1:9092")),
		ElasticsearchAddr: getenv("ELASTICSEARCH_ADDR", "http://127.0.0.1:9200"),
		MinIOEndpoint:     getenv("MINIO_ENDPOINT", "127.0.0.1:9000"),
		ShutdownTimeout:   time.Duration(getenvInt("SHUTDOWN_TIMEOUT_SECONDS", 10)) * time.Second,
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
