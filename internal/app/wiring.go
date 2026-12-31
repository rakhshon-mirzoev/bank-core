package app

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	accounthttp "github.com/rakhshon-mirzoev/bank-core/internal/accounts/http"
	accountrepository "github.com/rakhshon-mirzoev/bank-core/internal/accounts/repository"
	accountservice "github.com/rakhshon-mirzoev/bank-core/internal/accounts/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/auth"
	authhttp "github.com/rakhshon-mirzoev/bank-core/internal/auth/http"
	authrepository "github.com/rakhshon-mirzoev/bank-core/internal/auth/repository"
	authservice "github.com/rakhshon-mirzoev/bank-core/internal/auth/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/config"
	currencyhttp "github.com/rakhshon-mirzoev/bank-core/internal/currencies/http"
	currencyrepository "github.com/rakhshon-mirzoev/bank-core/internal/currencies/repository"
	currencyservice "github.com/rakhshon-mirzoev/bank-core/internal/currencies/service"
	customershttp "github.com/rakhshon-mirzoev/bank-core/internal/customers/http"
	customerrepository "github.com/rakhshon-mirzoev/bank-core/internal/customers/repository"
	customerservice "github.com/rakhshon-mirzoev/bank-core/internal/customers/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	ledgerrepository "github.com/rakhshon-mirzoev/bank-core/internal/ledger/repository"
	ledgerservice "github.com/rakhshon-mirzoev/bank-core/internal/ledger/service"
	notificationhttp "github.com/rakhshon-mirzoev/bank-core/internal/notifications/http"
	notificationrepository "github.com/rakhshon-mirzoev/bank-core/internal/notifications/repository"
	notificationservice "github.com/rakhshon-mirzoev/bank-core/internal/notifications/service"
	operationhttp "github.com/rakhshon-mirzoev/bank-core/internal/operations/http"
	operationrepository "github.com/rakhshon-mirzoev/bank-core/internal/operations/repository"
	operationservice "github.com/rakhshon-mirzoev/bank-core/internal/operations/service"
	outboxrepository "github.com/rakhshon-mirzoev/bank-core/internal/outbox/repository"
	outboxservice "github.com/rakhshon-mirzoev/bank-core/internal/outbox/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/ratelimit"
	usershttp "github.com/rakhshon-mirzoev/bank-core/internal/users/http"
	userrepository "github.com/rakhshon-mirzoev/bank-core/internal/users/repository"
	userservice "github.com/rakhshon-mirzoev/bank-core/internal/users/service"
)

type repositories struct {
	accounts      *accountrepository.AccountRepository
	customers     *customerrepository.CustomersRepository
	users         *userrepository.UserRepository
	refresh       *authrepository.RefreshTokenRepository
	ledger        *ledgerrepository.LedgerRepository
	operations    *operationrepository.OperationRepository
	rates         *currencyrepository.RateRepository
	outbox        *outboxrepository.OutboxRepository
	notifications *notificationrepository.NotificationRepository
	tx            *postgres.TxManager
}

func newRepositories(pool *pgxpool.Pool) repositories {
	return repositories{
		accounts:      accountrepository.NewAccountRepository(pool),
		customers:     customerrepository.NewCustomersRepository(pool),
		users:         userrepository.NewUserRepository(pool),
		refresh:       authrepository.NewRefreshTokenRepository(pool),
		ledger:        ledgerrepository.NewLedgerRepository(pool),
		operations:    operationrepository.NewOperationRepository(pool),
		rates:         currencyrepository.NewRateRepository(pool),
		outbox:        outboxrepository.NewOutboxRepository(pool),
		notifications: notificationrepository.NewNotificationRepository(pool),
		tx:            postgres.NewTxManager(pool),
	}
}

type services struct {
	accounts      *accountservice.AccountService
	customers     *customerservice.CustomerService
	users         *userservice.UserService
	deposits      *operationservice.DepositService
	transfers     *operationservice.TransferService
	exchanges     *operationservice.ExchangeService
	rates         *currencyservice.RateService
	histories     *operationservice.HistoryService
	sessions      *authservice.SessionService
	notifications *notificationservice.NotificationService
	tokens        *auth.TokenManager
}

func newServices(cfg config.AuthConfig, repositories repositories, logger *slog.Logger) (services, error) {
	tokens, err := auth.NewTokenManager(auth.TokenConfig{
		Secret:   cfg.JWTSecret,
		Issuer:   cfg.Issuer,
		Audience: cfg.Audience,
		TTL:      cfg.AccessTTL,
	})
	if err != nil {
		return services{}, fmt.Errorf("token manager: %w", err)
	}

	sessions, err := authservice.NewSessionService(
		repositories.users, repositories.refresh, repositories.tx, tokens, cfg.RefreshTTL, logger,
	)
	if err != nil {
		return services{}, fmt.Errorf("session service: %w", err)
	}

	ledger := ledgerservice.NewLedgerService(repositories.ledger, repositories.tx)

	return services{
		accounts:      accountservice.NewAccountService(repositories.accounts, repositories.tx),
		customers:     customerservice.NewCustomerService(repositories.customers),
		users:         userservice.NewUserService(repositories.users, repositories.customers, repositories.tx),
		deposits:      operationservice.NewDepositService(repositories.operations, ledger, repositories.tx),
		transfers:     operationservice.NewTransferService(repositories.operations, ledger, repositories.outbox, repositories.tx),
		exchanges:     operationservice.NewExchangeService(repositories.operations, ledger, repositories.tx),
		rates:         currencyservice.NewRateService(repositories.rates),
		histories:     operationservice.NewHistoryService(repositories.operations),
		notifications: notificationservice.NewNotificationService(repositories.notifications),
		sessions:      sessions,
		tokens:        tokens,
	}, nil
}

type handlers struct {
	accounts      *accounthttp.AccountHandler
	customers     *customershttp.CustomersHandler
	users         *usershttp.UsersHandler
	deposits      *operationhttp.DepositHandler
	transfers     *operationhttp.TransferHandler
	exchanges     *operationhttp.ExchangeHandler
	rates         *currencyhttp.RateHandler
	histories     *operationhttp.HistoryHandler
	notifications *notificationhttp.NotificationHandler
	sessions      *authhttp.SessionHandler
}

func newHandlers(services services, logger *slog.Logger) handlers {
	return handlers{
		accounts:      accounthttp.NewAccountHandler(services.accounts, logger),
		customers:     customershttp.NewCustomersHandler(services.customers, logger),
		users:         usershttp.NewUsersHandler(services.users, ratelimit.New(10, time.Hour), logger),
		deposits:      operationhttp.NewDepositHandler(services.deposits, logger),
		transfers:     operationhttp.NewTransferHandler(services.transfers, logger),
		histories:     operationhttp.NewHistoryHandler(services.histories, logger),
		exchanges:     operationhttp.NewExchangeHandler(services.exchanges, logger),
		rates:         currencyhttp.NewRateHandler(services.rates, logger),
		sessions:      authhttp.NewSessionHandler(services.sessions, ratelimit.New(5, 5*time.Minute), logger),
		notifications: notificationhttp.NewNotificationHandler(services.notifications, logger),
	}
}

func newOutboxWorker(repositories repositories, sender outboxservice.Sender, logger *slog.Logger) *outboxservice.Worker {
	return outboxservice.NewWorker(
		repositories.outbox, sender, repositories.tx, time.Second, logger,
	)
}
