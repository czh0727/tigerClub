package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/apperror"
)

func TestRegisterReturnsUnifiedResponseAndSummary(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	authClient := &fakeAuthClient{
		registerReply: &tigerclubv1.RegisterReply{Tokens: &tigerclubv1.AuthTokens{
			UserId:           1001,
			SessionId:        2001,
			AccessToken:      "tc_at_access",
			RefreshToken:     "tc_rt_refresh",
			AccessExpiresAt:  timestamppb.New(now.Add(15 * time.Minute)),
			RefreshExpiresAt: timestamppb.New(now.Add(30 * 24 * time.Hour)),
		}},
	}
	userClient := &fakeUserClient{summary: &tigerclubv1.GetUserSummaryReply{
		User: &tigerclubv1.UserSummary{
			UserId:      1001,
			Nickname:    "小虎",
			CreditScore: 60,
		},
	}}
	handler := newGatewayTestHandler(t, authClient, userClient, &fakeLimiter{allowed: true})
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/register",
		strings.NewReader(`{
			"account_type":"email",
			"account":"user@example.com",
			"password":"correct horse battery staple",
			"nickname":"小虎"
		}`),
	)
	request.RemoteAddr = "127.0.0.1:12345"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, expected := range []string{`"code":"0"`, `"user_id":1001`, `"nickname":"小虎"`, `"trace_id":"`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("response missing %s: %s", expected, body)
		}
	}
	if authClient.registerRequest.GetAccountType() != tigerclubv1.AccountType_ACCOUNT_TYPE_EMAIL {
		t.Fatalf("account type = %v", authClient.registerRequest.GetAccountType())
	}
}

func TestRegisterDegradesWhenUserSummaryIsUnavailable(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	handler := newGatewayTestHandler(
		t,
		&fakeAuthClient{registerReply: &tigerclubv1.RegisterReply{
			Tokens: &tigerclubv1.AuthTokens{
				UserId:           1002,
				SessionId:        2002,
				AccessToken:      "tc_at_access",
				RefreshToken:     "tc_rt_refresh",
				AccessExpiresAt:  timestamppb.New(now.Add(15 * time.Minute)),
				RefreshExpiresAt: timestamppb.New(now.Add(30 * 24 * time.Hour)),
			},
		}},
		&fakeUserClient{err: status.Error(codes.Unavailable, "user unavailable")},
		&fakeLimiter{allowed: true},
	)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/register",
		strings.NewReader(`{
			"account_type":"email",
			"account":"degraded@example.com",
			"password":"correct horse battery staple",
			"nickname":"降级用户"
		}`),
	)
	request.RemoteAddr = "127.0.0.1:12345"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"summary_unavailable":true`) {
		t.Fatalf("response did not declare summary degradation: %s", recorder.Body.String())
	}
}

func TestLoginMapsGRPCBusinessError(t *testing.T) {
	t.Parallel()
	st := status.New(codes.Unauthenticated, "账号或密码错误")
	st, err := st.WithDetails(&errdetails.ErrorInfo{
		Reason: apperror.CodeInvalidCredentials,
		Domain: "tigerclub",
	})
	if err != nil {
		t.Fatalf("WithDetails() error = %v", err)
	}
	handler := newGatewayTestHandler(
		t,
		&fakeAuthClient{loginError: st.Err()},
		&fakeUserClient{},
		&fakeLimiter{allowed: true},
	)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		strings.NewReader(`{
			"account_type":"email",
			"account":"user@example.com",
			"password":"incorrect password phrase"
		}`),
	)
	request.RemoteAddr = "127.0.0.1:12345"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), apperror.CodeInvalidCredentials) {
		t.Fatalf("unexpected body: %s", recorder.Body.String())
	}
}

func TestGatewayRateLimitAndUnknownJSONField(t *testing.T) {
	t.Parallel()
	limited := newGatewayTestHandler(
		t,
		&fakeAuthClient{},
		&fakeUserClient{},
		&fakeLimiter{allowed: false},
	)
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{}`))
	request.RemoteAddr = "127.0.0.1:12345"
	recorder := httptest.NewRecorder()
	limited.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("limited status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	handler := newGatewayTestHandler(
		t,
		&fakeAuthClient{},
		&fakeUserClient{},
		&fakeLimiter{allowed: true},
	)
	request = httptest.NewRequest(
		http.MethodPost,
		"/api/auth/login",
		strings.NewReader(`{
			"account_type":"email",
			"account":"user@example.com",
			"password":"correct horse battery staple",
			"unexpected":"value"
		}`),
	)
	request.RemoteAddr = "127.0.0.1:12345"
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestAuthenticateInjectsOnlyValidatedIdentity(t *testing.T) {
	t.Parallel()
	authClient := &fakeAuthClient{validateReply: &tigerclubv1.ValidateAccessTokenReply{
		UserId:    88,
		SessionId: 99,
	}}
	handler := newGatewayTestHandler(
		t,
		authClient,
		&fakeUserClient{},
		&fakeLimiter{allowed: true},
	)
	protected := handler.Authenticate(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		identity, ok := IdentityFromContext(request.Context())
		if !ok || identity.UserID != 88 || identity.SessionID != 99 {
			t.Fatalf("unexpected identity: %+v ok=%v", identity, ok)
		}
		writer.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/protected?user_id=777", nil)
	request.Header.Set("Authorization", "Bearer tc_at_test")
	recorder := httptest.NewRecorder()
	protected.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func newGatewayTestHandler(
	t *testing.T,
	authClient tigerclubv1.AuthServiceClient,
	userClient tigerclubv1.UserServiceClient,
	limiter RequestLimiter,
) *Handler {
	t.Helper()
	handler, err := NewHandler(
		authClient,
		userClient,
		limiter,
		HandlerConfig{
			RPCTimeout:          time.Second,
			MaxRequestBodyBytes: 4096,
			LoginLimit:          20,
			RegisterLimit:       5,
			RateWindow:          time.Minute,
		},
		zap.NewNop(),
	)
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	return handler
}

type fakeLimiter struct {
	allowed bool
	err     error
}

func (l *fakeLimiter) Allow(
	context.Context,
	string,
	string,
	int,
	time.Duration,
) (bool, time.Duration, error) {
	return l.allowed, time.Minute, l.err
}

type fakeAuthClient struct {
	registerRequest *tigerclubv1.RegisterRequest
	registerReply   *tigerclubv1.RegisterReply
	loginReply      *tigerclubv1.LoginReply
	loginError      error
	refreshReply    *tigerclubv1.RefreshReply
	logoutReply     *tigerclubv1.LogoutReply
	validateReply   *tigerclubv1.ValidateAccessTokenReply
	sessionReply    *tigerclubv1.GetSessionReply
}

func (c *fakeAuthClient) Register(
	_ context.Context,
	request *tigerclubv1.RegisterRequest,
	_ ...grpc.CallOption,
) (*tigerclubv1.RegisterReply, error) {
	c.registerRequest = request
	return c.registerReply, nil
}

func (c *fakeAuthClient) Login(
	context.Context,
	*tigerclubv1.LoginRequest,
	...grpc.CallOption,
) (*tigerclubv1.LoginReply, error) {
	return c.loginReply, c.loginError
}

func (c *fakeAuthClient) Refresh(
	context.Context,
	*tigerclubv1.RefreshRequest,
	...grpc.CallOption,
) (*tigerclubv1.RefreshReply, error) {
	return c.refreshReply, nil
}

func (c *fakeAuthClient) Logout(
	context.Context,
	*tigerclubv1.LogoutRequest,
	...grpc.CallOption,
) (*tigerclubv1.LogoutReply, error) {
	if c.logoutReply == nil {
		return &tigerclubv1.LogoutReply{Revoked: true}, nil
	}
	return c.logoutReply, nil
}

func (c *fakeAuthClient) ValidateAccessToken(
	context.Context,
	*tigerclubv1.ValidateAccessTokenRequest,
	...grpc.CallOption,
) (*tigerclubv1.ValidateAccessTokenReply, error) {
	return c.validateReply, nil
}

func (c *fakeAuthClient) GetSession(
	context.Context,
	*tigerclubv1.GetSessionRequest,
	...grpc.CallOption,
) (*tigerclubv1.GetSessionReply, error) {
	return c.sessionReply, nil
}

type fakeUserClient struct {
	summary *tigerclubv1.GetUserSummaryReply
	err     error
}

func (c *fakeUserClient) InitializeProfile(
	context.Context,
	*tigerclubv1.InitializeProfileRequest,
	...grpc.CallOption,
) (*tigerclubv1.InitializeProfileReply, error) {
	return nil, nil
}

func (c *fakeUserClient) ActivateProfile(
	context.Context,
	*tigerclubv1.ActivateProfileRequest,
	...grpc.CallOption,
) (*tigerclubv1.ActivateProfileReply, error) {
	return nil, nil
}

func (c *fakeUserClient) DeletePendingProfile(
	context.Context,
	*tigerclubv1.DeletePendingProfileRequest,
	...grpc.CallOption,
) (*tigerclubv1.DeletePendingProfileReply, error) {
	return nil, nil
}

func (c *fakeUserClient) GetUserSummary(
	context.Context,
	*tigerclubv1.GetUserSummaryRequest,
	...grpc.CallOption,
) (*tigerclubv1.GetUserSummaryReply, error) {
	return c.summary, c.err
}
