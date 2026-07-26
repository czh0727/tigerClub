// Package grpcclient creates TigerClub internal gRPC clients.
package grpcclient

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/tigerclub/tigerclub/internal/traceid"
)

// Dial creates a plaintext client connection for the private Compose network.
func Dial(target string) (*grpc.ClientConn, error) {
	return grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(traceInterceptor),
	)
}

func traceInterceptor(
	ctx context.Context,
	method string,
	req any,
	reply any,
	connection *grpc.ClientConn,
	invoker grpc.UnaryInvoker,
	options ...grpc.CallOption,
) error {
	if value := traceid.From(ctx); value != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-trace-id", value)
	}
	return invoker(ctx, method, req, reply, connection, options...)
}
