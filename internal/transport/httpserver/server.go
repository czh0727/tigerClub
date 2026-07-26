package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/tigerclub/tigerclub/internal/config"
	"github.com/tigerclub/tigerclub/internal/infra"
	"github.com/tigerclub/tigerclub/internal/observability"
)

type serviceModule struct {
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	HTTPPort    string   `json:"http_port"`
	DependsOn   []string `json:"depends_on"`
	KafkaTopics []string `json:"kafka_topics"`
}

func New(
	cfg config.Config,
	deps *infra.Dependencies,
	logger *zap.Logger,
	businessHandler http.Handler,
	metrics *observability.Metrics,
) *http.Server {
	mux := http.NewServeMux()
	module := moduleFor(cfg.ServiceName)

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, deps.Check(r.Context(), cfg.ServiceName))
	})

	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		status := deps.Check(r.Context(), cfg.ServiceName)
		if status.Status != "ok" {
			writeJSON(w, http.StatusServiceUnavailable, status)
			return
		}
		writeJSON(w, http.StatusOK, status)
	})

	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		metrics.WritePrometheus(w, deps.StartedAt)
	})

	mux.HandleFunc("/api/system/services", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, allModules())
	})

	if businessHandler != nil {
		mux.Handle("/api/", businessHandler)
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "route not found"})
			return
		}
		writeJSON(w, http.StatusOK, module)
	})

	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           requestLog(cfg.ServiceName, logger, metrics, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}
}

func requestLog(
	service string,
	logger *zap.Logger,
	metrics *observability.Metrics,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		metrics.ObserveOperation(
			"http",
			normalizedRoute(r.URL.Path),
			formatInt(int64(recorder.status)),
			time.Since(start),
		)
		logger.Info("http request",
			zap.String("service", service),
			zap.String("method", r.Method),
			zap.String("path", r.URL.Path),
			zap.Int("status", recorder.status),
			zap.String("trace_id", r.Header.Get("X-Trace-ID")),
			zap.Duration("cost", time.Since(start)),
		)
	})
}

func normalizedRoute(path string) string {
	switch path {
	case "/healthz", "/readyz", "/metrics", "/api/system/services",
		"/api/auth/register", "/api/auth/login", "/api/auth/refresh",
		"/api/auth/logout", "/api/auth/session", "/":
		return path
	default:
		return "other"
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func formatInt(v int64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func moduleFor(name string) serviceModule {
	for _, module := range allModules() {
		if module.Name == name {
			return module
		}
	}
	return serviceModule{
		Name:     name,
		Role:     "TigerClub service skeleton",
		HTTPPort: "dynamic",
	}
}

func allModules() []serviceModule {
	return []serviceModule{
		{Name: "gateway", Role: "API 接入、鉴权、聚合、限流和降级", HTTPPort: "8080", DependsOn: split("auth,user,item,feed,comment,order,chat,search,counter,notify")},
		{Name: "auth", Role: "注册登录、令牌管理和登录态缓存", HTTPPort: "8081", DependsOn: split("mysql,redis")},
		{Name: "user", Role: "用户资料、信用档案和交易统计", HTTPPort: "8082", DependsOn: split("mysql,redis")},
		{Name: "item", Role: "商品发布、编辑、审核状态和库存状态", HTTPPort: "8083", DependsOn: split("mysql,kafka,minio"), KafkaTopics: split("item-events,audit-events")},
		{Name: "audit", Role: "商品、评论和举报审核", HTTPPort: "8084", DependsOn: split("mysql,kafka"), KafkaTopics: split("audit-events")},
		{Name: "relation", Role: "关注、粉丝和关系链缓存", HTTPPort: "8085", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("relation-events")},
		{Name: "feed", Role: "关注信息流、发件箱和收件箱扩散", HTTPPort: "8086", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("item-events,relation-events")},
		{Name: "comment", Role: "商品评论、二级回复和热评", HTTPPort: "8087", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("comment-events")},
		{Name: "counter", Role: "浏览、点赞、收藏和成交计数", HTTPPort: "8088", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("counter-events,item-events,order-events")},
		{Name: "rank", Role: "热门商品、卖家和同城榜单", HTTPPort: "8089", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("counter-events")},
		{Name: "search", Role: "商品搜索、筛选、排序和索引同步", HTTPPort: "8090", DependsOn: split("elasticsearch,kafka"), KafkaTopics: split("item-events")},
		{Name: "chat", Role: "买卖双方私信、会话和已读回执", HTTPPort: "8091", DependsOn: split("mysql,kafka"), KafkaTopics: split("chat-events")},
		{Name: "order", Role: "下单、幂等、订单状态和库存冻结", HTTPPort: "8092", DependsOn: split("mysql,kafka,item"), KafkaTopics: split("order-events")},
		{Name: "notify", Role: "站内信、订单提醒和私信离线提醒", HTTPPort: "8093", DependsOn: split("mysql,redis,kafka"), KafkaTopics: split("item-events,comment-events,relation-events,order-events,chat-events,audit-events")},
		{Name: "id", Role: "趋势递增分布式编号生成", HTTPPort: "8094", DependsOn: split("")},
	}
}

func split(value string) []string {
	if value == "" {
		return nil
	}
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

func Shutdown(ctx context.Context, srv *http.Server) error {
	return srv.Shutdown(ctx)
}
