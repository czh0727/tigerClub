package grpcserver

import (
	"context"
	"net"
	"testing"

	"go.uber.org/zap"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/apperror"
	"github.com/tigerclub/tigerclub/internal/observability"
	"github.com/tigerclub/tigerclub/internal/user"
)

func TestUserGRPCContract(t *testing.T) {
	repository := &contractUserRepository{}
	listener := bufconn.Listen(1024 * 1024)
	server := NewUser(
		user.NewService(repository),
		zap.NewNop(),
		observability.NewMetrics("user"),
	)
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	connection, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient() error = %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	client := tigerclubv1.NewUserServiceClient(connection)

	reply, err := client.InitializeProfile(context.Background(), &tigerclubv1.InitializeProfileRequest{
		UserId:   42,
		Nickname: "契约用户",
	})
	if err != nil {
		t.Fatalf("InitializeProfile() error = %v", err)
	}
	if reply.GetUserId() != 42 || repository.initializeCalls != 1 {
		t.Fatalf("InitializeProfile() reply=%+v calls=%d", reply, repository.initializeCalls)
	}

	_, err = client.InitializeProfile(context.Background(), &tigerclubv1.InitializeProfileRequest{
		UserId:   0,
		Nickname: "非法用户",
	})
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument {
		t.Fatalf("invalid request status = %v", err)
	}
	var errorInfo *errdetails.ErrorInfo
	for _, detail := range st.Details() {
		if typed, matches := detail.(*errdetails.ErrorInfo); matches {
			errorInfo = typed
			break
		}
	}
	if errorInfo == nil || errorInfo.GetReason() != apperror.CodeInvalidArgument ||
		errorInfo.GetDomain() != "tigerclub" {
		t.Fatalf("ErrorInfo = %+v", errorInfo)
	}
}

type contractUserRepository struct {
	initializeCalls int
}

func (r *contractUserRepository) Initialize(context.Context, int64, string) error {
	r.initializeCalls++
	return nil
}

func (r *contractUserRepository) Activate(context.Context, int64) error {
	return nil
}

func (r *contractUserRepository) DeletePending(context.Context, int64) (bool, error) {
	return true, nil
}

func (r *contractUserRepository) GetSummary(_ context.Context, userID int64) (user.Summary, error) {
	return user.Summary{UserID: userID, Nickname: "契约用户"}, nil
}
