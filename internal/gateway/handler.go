package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/apperror"
	"github.com/tigerclub/tigerclub/internal/traceid"
)

// HandlerConfig contains public HTTP limits and downstream timeouts.
type HandlerConfig struct {
	RPCTimeout          time.Duration
	MaxRequestBodyBytes int64
	LoginLimit          int
	RegisterLimit       int
	RateWindow          time.Duration
	TrustedProxyCIDRs   []string
}

// RequestLimiter is the Gateway rate-limit boundary.
type RequestLimiter interface {
	Allow(context.Context, string, string, int, time.Duration) (bool, time.Duration, error)
}

// Handler exposes authentication HTTP endpoints through Gateway.
type Handler struct {
	authClient  tigerclubv1.AuthServiceClient
	userClient  tigerclubv1.UserServiceClient
	limiter     RequestLimiter
	config      HandlerConfig
	trustedNets []*net.IPNet
	logger      *zap.Logger
	mux         *http.ServeMux
}

// NewHandler creates the public authentication handler.
func NewHandler(
	authClient tigerclubv1.AuthServiceClient,
	userClient tigerclubv1.UserServiceClient,
	limiter RequestLimiter,
	config HandlerConfig,
	logger *zap.Logger,
) (*Handler, error) {
	trustedNets := make([]*net.IPNet, 0, len(config.TrustedProxyCIDRs))
	for _, value := range config.TrustedProxyCIDRs {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return nil, apperror.Wrap(apperror.CodeInvalidArgument, "可信代理网段配置错误", err)
		}
		trustedNets = append(trustedNets, network)
	}
	handler := &Handler{
		authClient:  authClient,
		userClient:  userClient,
		limiter:     limiter,
		config:      config,
		trustedNets: trustedNets,
		logger:      logger,
		mux:         http.NewServeMux(),
	}
	handler.mux.HandleFunc("POST /api/auth/register", handler.register)
	handler.mux.HandleFunc("POST /api/auth/login", handler.login)
	handler.mux.HandleFunc("POST /api/auth/refresh", handler.refresh)
	handler.mux.HandleFunc("POST /api/auth/logout", handler.logout)
	handler.mux.HandleFunc("GET /api/auth/session", handler.session)
	return handler, nil
}

// ServeHTTP generates a trace ID and dispatches public routes.
func (h *Handler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	traceValue := request.Header.Get("X-Trace-ID")
	request = request.WithContext(traceid.With(request.Context(), traceValue))
	request.Header.Set("X-Trace-ID", traceid.From(request.Context()))
	writer.Header().Set("X-Trace-ID", traceid.From(request.Context()))
	h.mux.ServeHTTP(writer, request)
}

type registerRequest struct {
	AccountType string `json:"account_type"`
	Account     string `json:"account"`
	Password    string `json:"password"`
	Nickname    string `json:"nickname"`
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
}

type loginRequest struct {
	AccountType string `json:"account_type"`
	Account     string `json:"account"`
	Password    string `json:"password"`
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type authData struct {
	UserID             int64        `json:"user_id"`
	SessionID          int64        `json:"session_id"`
	AccessToken        string       `json:"access_token"`
	RefreshToken       string       `json:"refresh_token"`
	AccessExpiresAt    string       `json:"access_expires_at"`
	RefreshExpiresAt   string       `json:"refresh_expires_at"`
	User               *userSummary `json:"user,omitempty"`
	SummaryUnavailable bool         `json:"summary_unavailable"`
}

type userSummary struct {
	UserID      int64  `json:"user_id"`
	Nickname    string `json:"nickname"`
	AvatarURL   string `json:"avatar_url"`
	CreditScore int32  `json:"credit_score"`
}

type sessionData struct {
	UserID           int64  `json:"user_id"`
	SessionID        int64  `json:"session_id"`
	DeviceID         string `json:"device_id,omitempty"`
	DeviceName       string `json:"device_name,omitempty"`
	AccessExpiresAt  string `json:"access_expires_at"`
	RefreshExpiresAt string `json:"refresh_expires_at"`
	CreatedAt        string `json:"created_at"`
}

type envelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
	TraceID string `json:"trace_id"`
}

func (h *Handler) register(writer http.ResponseWriter, request *http.Request) {
	if !h.allow(writer, request, "register", h.config.RegisterLimit) {
		return
	}
	var input registerRequest
	if err := h.decode(writer, request, &input); err != nil {
		h.writeError(writer, request, apperror.New(apperror.CodeInvalidArgument, "请求 JSON 格式错误"))
		return
	}
	accountType, err := parseAccountType(input.AccountType)
	if err != nil {
		h.writeError(writer, request, err)
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	reply, err := h.authClient.Register(ctx, &tigerclubv1.RegisterRequest{
		AccountType: accountType,
		Account:     input.Account,
		Password:    input.Password,
		Nickname:    input.Nickname,
		DeviceId:    input.DeviceID,
		DeviceName:  input.DeviceName,
	})
	if err != nil {
		h.writeRPCError(writer, request, err)
		return
	}
	h.writeAuthSuccess(writer, request, reply.GetTokens())
}

func (h *Handler) login(writer http.ResponseWriter, request *http.Request) {
	if !h.allow(writer, request, "login", h.config.LoginLimit) {
		return
	}
	var input loginRequest
	if err := h.decode(writer, request, &input); err != nil {
		h.writeError(writer, request, apperror.New(apperror.CodeInvalidArgument, "请求 JSON 格式错误"))
		return
	}
	accountType, err := parseAccountType(input.AccountType)
	if err != nil {
		h.writeError(writer, request, err)
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	reply, err := h.authClient.Login(ctx, &tigerclubv1.LoginRequest{
		AccountType: accountType,
		Account:     input.Account,
		Password:    input.Password,
		DeviceId:    input.DeviceID,
		DeviceName:  input.DeviceName,
	})
	if err != nil {
		h.writeRPCError(writer, request, err)
		return
	}
	h.writeAuthSuccess(writer, request, reply.GetTokens())
}

func (h *Handler) refresh(writer http.ResponseWriter, request *http.Request) {
	var input refreshRequest
	if err := h.decode(writer, request, &input); err != nil {
		h.writeError(writer, request, apperror.New(apperror.CodeInvalidArgument, "请求 JSON 格式错误"))
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	reply, err := h.authClient.Refresh(
		ctx,
		&tigerclubv1.RefreshRequest{RefreshToken: input.RefreshToken},
	)
	if err != nil {
		h.writeRPCError(writer, request, err)
		return
	}
	h.writeAuthSuccess(writer, request, reply.GetTokens())
}

func (h *Handler) logout(writer http.ResponseWriter, request *http.Request) {
	token, ok := bearerToken(request)
	if !ok {
		h.writeError(writer, request, apperror.New(apperror.CodeSessionInvalid, "缺少 access token"))
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	_, err := h.authClient.Logout(ctx, &tigerclubv1.LogoutRequest{AccessToken: token})
	if err != nil {
		h.writeRPCError(writer, request, err)
		return
	}
	h.writeJSON(writer, request, http.StatusOK, envelope{
		Code:    "0",
		Message: "success",
		Data:    map[string]bool{"revoked": true},
		TraceID: traceid.From(request.Context()),
	})
}

func (h *Handler) session(writer http.ResponseWriter, request *http.Request) {
	token, ok := bearerToken(request)
	if !ok {
		h.writeError(writer, request, apperror.New(apperror.CodeSessionInvalid, "缺少 access token"))
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	reply, err := h.authClient.GetSession(
		ctx,
		&tigerclubv1.GetSessionRequest{AccessToken: token},
	)
	if err != nil {
		h.writeRPCError(writer, request, err)
		return
	}
	h.writeJSON(writer, request, http.StatusOK, envelope{
		Code:    "0",
		Message: "success",
		Data: sessionData{
			UserID:           reply.GetUserId(),
			SessionID:        reply.GetSessionId(),
			DeviceID:         reply.GetDeviceId(),
			DeviceName:       reply.GetDeviceName(),
			AccessExpiresAt:  formatTimestamp(reply.GetAccessExpiresAt()),
			RefreshExpiresAt: formatTimestamp(reply.GetRefreshExpiresAt()),
			CreatedAt:        formatTimestamp(reply.GetCreatedAt()),
		},
		TraceID: traceid.From(request.Context()),
	})
}

func (h *Handler) writeAuthSuccess(
	writer http.ResponseWriter,
	request *http.Request,
	tokens *tigerclubv1.AuthTokens,
) {
	data := authData{
		UserID:             tokens.GetUserId(),
		SessionID:          tokens.GetSessionId(),
		AccessToken:        tokens.GetAccessToken(),
		RefreshToken:       tokens.GetRefreshToken(),
		AccessExpiresAt:    formatTimestamp(tokens.GetAccessExpiresAt()),
		RefreshExpiresAt:   formatTimestamp(tokens.GetRefreshExpiresAt()),
		SummaryUnavailable: false,
	}
	ctx, cancel := context.WithTimeout(request.Context(), h.config.RPCTimeout)
	defer cancel()
	summaryReply, err := h.userClient.GetUserSummary(
		ctx,
		&tigerclubv1.GetUserSummaryRequest{UserId: tokens.GetUserId()},
	)
	if err != nil {
		data.SummaryUnavailable = true
		h.logger.Warn(
			"user summary unavailable",
			zap.String("trace_id", traceid.From(request.Context())),
			zap.Int64("user_id", tokens.GetUserId()),
			zap.Error(err),
		)
	} else if summary := summaryReply.GetUser(); summary != nil {
		data.User = &userSummary{
			UserID:      summary.GetUserId(),
			Nickname:    summary.GetNickname(),
			AvatarURL:   summary.GetAvatarUrl(),
			CreditScore: summary.GetCreditScore(),
		}
	}
	h.writeJSON(writer, request, http.StatusOK, envelope{
		Code:    "0",
		Message: "success",
		Data:    data,
		TraceID: traceid.From(request.Context()),
	})
}

func (h *Handler) allow(
	writer http.ResponseWriter,
	request *http.Request,
	route string,
	limit int,
) bool {
	ip := h.clientIP(request)
	allowed, retryAfter, err := h.limiter.Allow(
		request.Context(),
		ip,
		route,
		limit,
		h.config.RateWindow,
	)
	if err != nil {
		h.writeError(
			writer,
			request,
			apperror.Wrap(apperror.CodeDependencyUnavailable, "限流服务暂时不可用", err),
		)
		return false
	}
	if !allowed {
		writer.Header().Set("Retry-After", strconv.FormatInt(int64(retryAfter.Seconds()), 10))
		h.writeError(
			writer,
			request,
			apperror.WithRetry(apperror.CodeRateLimited, "请求过于频繁", retryAfter),
		)
		return false
	}
	return true
}

func (h *Handler) decode(writer http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(writer, request.Body, h.config.MaxRequestBodyBytes)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func (h *Handler) writeRPCError(writer http.ResponseWriter, request *http.Request, err error) {
	appErr := applicationErrorFromRPC(err)
	h.writeError(writer, request, appErr)
}

func (h *Handler) writeError(writer http.ResponseWriter, request *http.Request, err error) {
	appErr, ok := apperror.As(err)
	if !ok {
		appErr = apperror.New(apperror.CodeInternal, "服务内部错误")
	}
	if appErr.RetryAfter > 0 {
		writer.Header().Set(
			"Retry-After",
			strconv.FormatInt(int64(appErr.RetryAfter.Seconds()), 10),
		)
	}
	h.writeJSON(writer, request, httpStatus(appErr.Code), envelope{
		Code:    appErr.Code,
		Message: appErr.Message,
		TraceID: traceid.From(request.Context()),
	})
}

func (h *Handler) writeJSON(
	writer http.ResponseWriter,
	_ *http.Request,
	httpStatus int,
	value envelope,
) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(httpStatus)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		h.logger.Warn("write gateway response failed", zap.Error(err))
	}
}

func (h *Handler) clientIP(request *http.Request) string {
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		host = request.RemoteAddr
	}
	remoteIP := net.ParseIP(host)
	if remoteIP == nil || !h.isTrustedProxy(remoteIP) {
		return host
	}
	for _, value := range strings.Split(request.Header.Get("X-Forwarded-For"), ",") {
		if parsed := net.ParseIP(strings.TrimSpace(value)); parsed != nil {
			return parsed.String()
		}
	}
	return host
}

func (h *Handler) isTrustedProxy(ip net.IP) bool {
	for _, network := range h.trustedNets {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func parseAccountType(value string) (tigerclubv1.AccountType, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "phone":
		return tigerclubv1.AccountType_ACCOUNT_TYPE_PHONE, nil
	case "email":
		return tigerclubv1.AccountType_ACCOUNT_TYPE_EMAIL, nil
	default:
		return tigerclubv1.AccountType_ACCOUNT_TYPE_UNSPECIFIED,
			apperror.New(apperror.CodeInvalidArgument, "account_type 只能是 phone 或 email")
	}
}

func bearerToken(request *http.Request) (string, bool) {
	value := request.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(value, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(value, prefix))
	return token, token != ""
}

func formatTimestamp(value *timestamppb.Timestamp) string {
	if value == nil {
		return ""
	}
	return value.AsTime().UTC().Format(time.RFC3339Nano)
}

func applicationErrorFromRPC(err error) *apperror.Error {
	st, ok := status.FromError(err)
	if !ok {
		return apperror.New(apperror.CodeDependencyUnavailable, "下游服务暂时不可用")
	}
	for _, detail := range st.Details() {
		info, ok := detail.(interface {
			GetReason() string
			GetMetadata() map[string]string
		})
		if !ok || info.GetReason() == "" {
			continue
		}
		appErr := apperror.New(info.GetReason(), st.Message())
		if value := info.GetMetadata()["retry_after_seconds"]; value != "" {
			seconds, parseErr := strconv.ParseInt(value, 10, 64)
			if parseErr == nil && seconds > 0 {
				appErr.RetryAfter = time.Duration(seconds) * time.Second
			}
		}
		return appErr
	}
	return apperror.New(apperror.CodeDependencyUnavailable, "下游服务暂时不可用")
}

func httpStatus(code string) int {
	switch code {
	case apperror.CodeInvalidArgument:
		return http.StatusBadRequest
	case apperror.CodeInvalidCredentials, apperror.CodeSessionInvalid, apperror.CodeRefreshInvalid:
		return http.StatusUnauthorized
	case apperror.CodeAccountExists, apperror.CodeRefreshConflict:
		return http.StatusConflict
	case apperror.CodeAccountCooldown:
		return http.StatusLocked
	case apperror.CodeRateLimited:
		return http.StatusTooManyRequests
	case apperror.CodeRegistrationPending, apperror.CodeDependencyUnavailable:
		return http.StatusServiceUnavailable
	case apperror.CodeNotFound:
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}
