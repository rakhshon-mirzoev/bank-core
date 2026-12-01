package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rakhshon-mirzoev/bank-core/internal/config"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
)

type App struct {
	server *http.Server
	pool   *pgxpool.Pool
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.Default()
	}

	pool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize PostgreSQL: %w", err)
	}

	repositories := newRepositories(pool)
	services := newServices(repositories)
	handlers := newHandlers(services, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/accounts", handlers.accounts.OpenAccount)
	mux.HandleFunc("/api/v1/customers", handlers.customers.CreateCustomer)

	server := &http.Server{
		Addr:              cfg.Port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return &App{
		server: server,
		pool:   pool,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- a.server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := a.server.Shutdown(shutdownCtx); err != nil {
			closeErr := a.server.Close()
			if closeErr != nil {
				return errors.Join(
					fmt.Errorf("shutdown HTTP server: %w", err),
					fmt.Errorf("force close HTTP server: %w", closeErr),
				)
			}
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}

		if err := <-serverErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP during shutdown: %w", err)
		}
		return nil
	}
}

func (a *App) Close() {
	a.pool.Close()
}
