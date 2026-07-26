package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	tigerclubv1 "github.com/tigerclub/tigerclub/api/gen/tigerclub/v1"
	"github.com/tigerclub/tigerclub/internal/auth"
	authmysql "github.com/tigerclub/tigerclub/internal/auth/mysqlrepo"
	"github.com/tigerclub/tigerclub/internal/auth/rediscache"
	"github.com/tigerclub/tigerclub/internal/config"
	"github.com/tigerclub/tigerclub/internal/gateway"
	"github.com/tigerclub/tigerclub/internal/infra"
	"github.com/tigerclub/tigerclub/internal/observability"
	"github.com/tigerclub/tigerclub/internal/transport/grpcclient"
	"github.com/tigerclub/tigerclub/internal/transport/grpcserver"
	"github.com/tigerclub/tigerclub/internal/transport/httpserver"
	"github.com/tigerclub/tigerclub/internal/user"
	usermysql "github.com/tigerclub/tigerclub/internal/user/mysqlrepo"
)

func Run(ctx context.Context, cfg config.Config) error {
	logger, err := zap.NewProduction()
	if err != nil {
		return err
	}
	defer logger.Sync()

	deps, err := infra.NewDependencies(ctx, cfg)
	if err != nil {
		return err
	}
	defer deps.Close()
	metrics := observability.NewMetrics(cfg.ServiceName)

	var businessHandler http.Handler
	var rpcServer *grpc.Server
	var rpcListener net.Listener
	var authService *auth.Service
	var connections []*grpc.ClientConn

	switch cfg.ServiceName {
	case "gateway":
		authConnection, err := grpcclient.Dial(cfg.AuthGRPCAddr)
		if err != nil {
			return fmt.Errorf("dial auth grpc: %w", err)
		}
		connections = append(connections, authConnection)
		userConnection, err := grpcclient.Dial(cfg.UserGRPCAddr)
		if err != nil {
			return fmt.Errorf("dial user grpc: %w", err)
		}
		connections = append(connections, userConnection)
		handler, err := gateway.NewHandler(
			tigerclubv1.NewAuthServiceClient(authConnection),
			tigerclubv1.NewUserServiceClient(userConnection),
			gateway.NewRateLimiter(deps.Redis, cfg.RedisTimeout, cfg.AuthHMACSecret),
			gateway.HandlerConfig{
				RPCTimeout:          cfg.RPCTimeout,
				MaxRequestBodyBytes: cfg.MaxRequestBodyBytes,
				LoginLimit:          cfg.GatewayLoginLimit,
				RegisterLimit:       cfg.GatewayRegisterLimit,
				RateWindow:          cfg.GatewayRateWindow,
				TrustedProxyCIDRs:   cfg.TrustedProxyCIDRs,
			},
			logger,
		)
		if err != nil {
			return fmt.Errorf("create gateway handler: %w", err)
		}
		businessHandler = handler
	case "auth":
		userConnection, err := grpcclient.Dial(cfg.UserGRPCAddr)
		if err != nil {
			return fmt.Errorf("dial user grpc: %w", err)
		}
		connections = append(connections, userConnection)
		passwords, err := auth.NewPasswordHasher(auth.PasswordParams{
			MemoryKiB:     cfg.ArgonMemoryKiB,
			Iterations:    cfg.ArgonIterations,
			Parallelism:   cfg.ArgonParallelism,
			SaltLength:    cfg.ArgonSaltLength,
			KeyLength:     cfg.ArgonKeyLength,
			MaxConcurrent: cfg.ArgonMaxConcurrent,
			MinChars:      cfg.PasswordMinChars,
			MaxChars:      cfg.PasswordMaxChars,
			MaxBytes:      cfg.PasswordMaxBytes,
		})
		if err != nil {
			return fmt.Errorf("create password hasher: %w", err)
		}
		passwords.SetMetrics(metrics)
		tokens, err := auth.NewTokenGenerator(cfg.TokenBytes)
		if err != nil {
			return fmt.Errorf("create token generator: %w", err)
		}
		cache := rediscache.New(
			deps.Redis,
			cfg.RedisTimeout,
			cfg.AuthHMACSecret,
			cfg.LoginFreeFailures,
			cfg.LoginCooldowns,
			cfg.LoginFailureTTL,
		)
		authService, err = auth.NewService(
			ctx,
			authmysql.New(deps.DB, cfg.DatabaseTimeout),
			cache,
			cache,
			grpcclient.NewProfileClient(
				tigerclubv1.NewUserServiceClient(userConnection),
				cfg.RPCTimeout,
			),
			passwords,
			tokens,
			auth.ServiceConfig{
				AccessTokenTTL:  cfg.AccessTokenTTL,
				RefreshTokenTTL: cfg.RefreshTokenTTL,
				RegistrationTTL: cfg.RegistrationTTL,
			},
			logger,
		)
		if err != nil {
			return fmt.Errorf("create auth service: %w", err)
		}
		authService.SetMetrics(metrics)
		rpcServer = grpcserver.NewAuth(authService, logger, metrics)
	case "user":
		userService := user.NewService(usermysql.New(deps.DB, cfg.DatabaseTimeout))
		rpcServer = grpcserver.NewUser(userService, logger, metrics)
	}

	for _, connection := range connections {
		defer connection.Close()
	}
	if rpcServer != nil {
		rpcListener, err = net.Listen("tcp", cfg.GRPCAddr)
		if err != nil {
			return fmt.Errorf("listen grpc: %w", err)
		}
	}

	srv := httpserver.New(cfg, deps, logger, businessHandler, metrics)
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		logger.Info("starting service", zap.String("service", cfg.ServiceName), zap.String("http_addr", cfg.HTTPAddr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	if rpcServer != nil {
		group.Go(func() error {
			logger.Info(
				"starting grpc server",
				zap.String("service", cfg.ServiceName),
				zap.String("grpc_addr", cfg.GRPCAddr),
			)
			if err := rpcServer.Serve(rpcListener); err != nil &&
				!errors.Is(err, grpc.ErrServerStopped) {
				return err
			}
			return nil
		})
	}
	if authService != nil {
		group.Go(func() error {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-groupCtx.Done():
					return nil
				case <-ticker.C:
					reconcileCtx, cancel := context.WithTimeout(groupCtx, cfg.RPCTimeout*3)
					err := authService.ReconcileOnce(reconcileCtx, 100)
					cancel()
					if err != nil {
						logger.Warn("registration reconciliation failed", zap.Error(err))
					}
				}
			}
		})
	}
	group.Go(func() error {
		<-groupCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		if rpcServer != nil {
			stopped := make(chan struct{})
			go func() {
				rpcServer.GracefulStop()
				close(stopped)
			}()
			select {
			case <-stopped:
			case <-shutdownCtx.Done():
				rpcServer.Stop()
			}
		}
		return nil
	})
	return group.Wait()
}
