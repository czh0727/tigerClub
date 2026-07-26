package grpcserver

import (
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/auth"
	"github.com/tigerclub/tigerclub/internal/observability"
	"github.com/tigerclub/tigerclub/internal/user"
)

// NewAuth creates an Auth gRPC server.
func NewAuth(
	service *auth.Service,
	logger *zap.Logger,
	metrics *observability.Metrics,
) *grpc.Server {
	server := grpc.NewServer(grpc.UnaryInterceptor(unaryInterceptor(logger, metrics)))
	tigerclubv1.RegisterAuthServiceServer(server, &authServer{service: service})
	reflection.Register(server)
	return server
}

// NewUser creates a User gRPC server.
func NewUser(
	service *user.Service,
	logger *zap.Logger,
	metrics *observability.Metrics,
) *grpc.Server {
	server := grpc.NewServer(grpc.UnaryInterceptor(unaryInterceptor(logger, metrics)))
	tigerclubv1.RegisterUserServiceServer(server, &userServer{service: service})
	reflection.Register(server)
	return server
}
