package infra

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/IBM/sarama"
	"github.com/elastic/go-elasticsearch/v8"
	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"github.com/tigerclub/tigerclub/internal/config"
)

type Dependencies struct {
	DB            *sql.DB
	Redis         *redis.Client
	KafkaBrokers  []string
	Elasticsearch *elasticsearch.Client
	StartedAt     time.Time
}

type HealthStatus struct {
	Service      string            `json:"service"`
	Status       string            `json:"status"`
	Dependencies map[string]string `json:"dependencies"`
	StartedAt    time.Time         `json:"started_at"`
	CheckedAt    time.Time         `json:"checked_at"`
}

func NewDependencies(ctx context.Context, cfg config.Config) (*Dependencies, error) {
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)

	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
	})

	es, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses: []string{cfg.ElasticsearchAddr},
	})
	if err != nil {
		return nil, err
	}

	deps := &Dependencies{
		DB:            db,
		Redis:         rdb,
		KafkaBrokers:  cfg.KafkaBrokers,
		Elasticsearch: es,
		StartedAt:     time.Now(),
	}

	// Do a light dependency pass on startup. Services still start so local
	// development can inspect partial infrastructure through /healthz.
	_ = deps.Check(ctx, cfg.ServiceName)
	return deps, nil
}

func (d *Dependencies) Close() {
	if d.Redis != nil {
		_ = d.Redis.Close()
	}
	if d.DB != nil {
		_ = d.DB.Close()
	}
}

func (d *Dependencies) Check(ctx context.Context, service string) HealthStatus {
	depStatus := map[string]string{
		"mysql":         "unknown",
		"redis":         "unknown",
		"kafka":         "unknown",
		"elasticsearch": "unknown",
	}
	status := "ok"

	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := d.DB.PingContext(checkCtx); err != nil {
		depStatus["mysql"] = err.Error()
		status = "degraded"
	} else {
		depStatus["mysql"] = "ok"
	}

	if err := d.Redis.Ping(checkCtx).Err(); err != nil {
		depStatus["redis"] = err.Error()
		status = "degraded"
	} else {
		depStatus["redis"] = "ok"
	}

	if len(d.KafkaBrokers) == 0 {
		depStatus["kafka"] = "no brokers configured"
		status = "degraded"
	} else if err := checkKafka(d.KafkaBrokers); err != nil {
		depStatus["kafka"] = err.Error()
		status = "degraded"
	} else {
		depStatus["kafka"] = "ok"
	}

	if res, err := d.Elasticsearch.Info(
		d.Elasticsearch.Info.WithContext(checkCtx),
	); err != nil {
		depStatus["elasticsearch"] = err.Error()
		status = "degraded"
	} else {
		_ = res.Body.Close()
		if res.StatusCode >= http.StatusBadRequest {
			depStatus["elasticsearch"] = res.Status()
			status = "degraded"
		} else {
			depStatus["elasticsearch"] = "ok"
		}
	}

	return HealthStatus{
		Service:      service,
		Status:       status,
		Dependencies: depStatus,
		StartedAt:    d.StartedAt,
		CheckedAt:    time.Now(),
	}
}

func checkKafka(brokers []string) error {
	cfg := sarama.NewConfig()
	cfg.Version = sarama.V3_7_0_0
	cfg.Net.DialTimeout = 2 * time.Second
	cfg.Net.ReadTimeout = 2 * time.Second
	cfg.Net.WriteTimeout = 2 * time.Second

	client, err := sarama.NewClient(brokers, cfg)
	if err != nil {
		return err
	}
	defer client.Close()
	_, err = client.Topics()
	return err
}
