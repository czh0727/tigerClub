package grpcserver

import (
	"context"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/tigerclub/tigerclub/internal/observability"
	"github.com/tigerclub/tigerclub/internal/traceid"
)

func unaryInterceptor(
	logger *zap.Logger,
	metrics *observability.Metrics,
) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		traceValue := ""
		if incoming, ok := metadata.FromIncomingContext(ctx); ok {
			values := incoming.Get("x-trace-id")
			if len(values) > 0 && traceid.Valid(values[0]) {
				traceValue = values[0]
			}
		}
		ctx = traceid.With(ctx, traceValue)
		response, err := handler(ctx, req)
		metrics.ObserveOperation(
			"grpc",
			info.FullMethod,
			status.Code(err).String(),
			time.Since(start),
		)
		fields := []zap.Field{
			zap.String("method", info.FullMethod),
			zap.String("trace_id", traceid.From(ctx)),
		}
		if err != nil {
			fields = append(fields, zap.Error(err))
			logger.Warn("grpc request", fields...)
		} else {
			logger.Info("grpc request", fields...)
		}
		return response, err
	}
}
