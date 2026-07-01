package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"

	"github.com/tigerclub/tigerclub/internal/config"
	"github.com/tigerclub/tigerclub/internal/infra"
	"github.com/tigerclub/tigerclub/internal/transport/httpserver"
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

	srv := httpserver.New(cfg, deps, logger)
	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting service", zap.String("service", cfg.ServiceName), zap.String("http_addr", cfg.HTTPAddr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	case err := <-errCh:
		return err
	}
}

func pingDB(ctx context.Context, db *sql.DB) error {
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return db.PingContext(pingCtx)
}
