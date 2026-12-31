package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	"github.com/rakhshon-mirzoev/bank-core/internal/config"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/httpx"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	notificationkafka "github.com/rakhshon-mirzoev/bank-core/internal/notifications/kafka"
	outboxkafka "github.com/rakhshon-mirzoev/bank-core/internal/outbox/kafka"
	outboxservice "github.com/rakhshon-mirzoev/bank-core/internal/outbox/service"
	usermodel "github.com/rakhshon-mirzoev/bank-core/internal/users/model"
)

type App struct {
	server   *http.Server
	pool     *pgxpool.Pool
	worker   *outboxservice.Worker
	sender   *outboxkafka.Sender
	consumer *notificationkafka.Consumer
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.Default()
	}

	pool, err := postgres.NewPool(ctx, postgresConfig(cfg.DB))
	if err != nil {
		return nil, fmt.Errorf("initialize PostgreSQL: %w", err)
	}

	repositories := newRepositories(pool)
	services, err := newServices(cfg.Auth, repositories, logger)
	if err != nil {
		pool.Close()
		return nil, err
	}
	handlers := newHandlers(services, logger)

	server := &http.Server{
		Addr:              cfg.Port,
		Handler:           routes(handlers, services.tokens, pool, logger),
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sender, err := outboxkafka.NewSender(cfg.Kafka.Brokers, cfg.Kafka.TransfersTopic)
	if err != nil {
		pool.Close()
		return nil, err
	}

	consumer, err := notificationkafka.NewConsumer(cfg.Kafka.Brokers, cfg.Kafka.TransfersTopic, services.notifications, logger)
	if err != nil {
		sender.Close()
		pool.Close()
		return nil, err
	}

	return &App{
		server:   server,
		pool:     pool,
		worker:   newOutboxWorker(repositories, sender, logger),
		sender:   sender,
		consumer: consumer,
	}, nil
}

func routes(h handlers, tokens auth.TokenParser, db pinger, logger *slog.Logger) http.Handler {
	authn := auth.Authenticate(tokens)
	customer := func(next http.HandlerFunc) http.Handler {
		return authn(auth.RequireRole(usermodel.RoleCustomer)(next))
	}
	admin := func(next http.HandlerFunc) http.Handler {
		return authn(auth.RequireRole(usermodel.RoleAdmin)(next))
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz(db, logger))

	mux.HandleFunc("POST /api/v1/auth/register", h.users.Register)
	mux.HandleFunc("POST /api/v1/auth/login", h.sessions.Login)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.sessions.Refresh)
	mux.HandleFunc("POST /api/v1/auth/logout", h.sessions.Logout)

	mux.Handle("GET /api/v1/me/accounts", customer(h.accounts.ListMyAccounts))
	mux.Handle("POST /api/v1/me/accounts", customer(h.accounts.OpenMyAccount))
	mux.Handle("POST /api/v1/me/transfers", customer(h.transfers.Create))
	mux.Handle("POST /api/v1/me/exchanges", customer(h.exchanges.Create))
	mux.Handle("GET /api/v1/me/accounts/{id}/operations", customer(h.histories.List))
	mux.Handle("GET /api/v1/me/notifications", customer(h.notifications.List))
	mux.Handle("POST /api/v1/me/notifications/{id}/read", customer(h.notifications.MarkRead))

	mux.Handle("POST /api/v1/admin/customers", admin(h.customers.CreateCustomer))
	mux.Handle("POST /api/v1/admin/customers/{id}/accounts", admin(h.accounts.OpenForCustomer))
	mux.Handle("POST /api/v1/admin/accounts/{id}/deposits", admin(h.deposits.Create))
	mux.Handle("POST /api/v1/admin/accounts/{id}/block", admin(h.accounts.Block))
	mux.Handle("POST /api/v1/admin/accounts/{id}/unblock", admin(h.accounts.Unblock))
	mux.Handle("POST /api/v1/admin/customers/{id}/block", admin(h.customers.Block))
	mux.Handle("POST /api/v1/admin/customers/{id}/unblock", admin(h.customers.Unblock))
	mux.Handle("PUT /api/v1/admin/exchange-rates/{currency}", admin(h.rates.Set))

	// Порядок важен: RequestID → AccessLog → Recover → mux.
	return httpx.Chain(mux,
		httpx.RequestID,
		httpx.AccessLog(logger),
		httpx.Recover(logger),
	)
}

func (a *App) Run(ctx context.Context) error {
	stopWorker := a.startBackground(ctx)
	defer stopWorker()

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
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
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

func (a *App) startBackground(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)

	var wg sync.WaitGroup
	wg.Go(func() { a.worker.Run(ctx) })
	wg.Go(func() { a.consumer.Run(ctx) })

	return func() {
		cancel()
		wg.Wait()
	}
}

func (a *App) Close() {
	a.consumer.Close()
	a.sender.Close()
	a.pool.Close()
}

func postgresConfig(c config.DBConfig) postgres.Config {
	return postgres.Config{
		Host:                   c.Host,
		Port:                   c.Port,
		Name:                   c.Name,
		User:                   c.User,
		Password:               c.Password,
		SslMode:                c.SSLMode,
		TimeZone:               c.TimeZone,
		AppName:                c.AppName,
		MaxConns:               c.MaxConns,
		MinConns:               c.MinConns,
		MaxConnLifeTime:        c.MaxConnLifetime,
		MaxConnIdleTime:        c.MaxConnIdleTime,
		HealthCheckPeriod:      c.HealthCheckPeriod,
		ConnectTimeout:         c.ConnectTimeout,
		StatementTimeout:       c.StatementTimeout,
		LockTimeout:            c.LockTimeout,
		IdleInTxSessionTimeout: c.IdleInTxSessionTimeout,
	}
}
