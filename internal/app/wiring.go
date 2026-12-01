package app

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rakhshon-mirzoev/bank-core/internal/accounts/http"
	accountrepository "github.com/rakhshon-mirzoev/bank-core/internal/accounts/repository"
	accountservice "github.com/rakhshon-mirzoev/bank-core/internal/accounts/service"
	"github.com/rakhshon-mirzoev/bank-core/internal/customers/http"
	customerrepository "github.com/rakhshon-mirzoev/bank-core/internal/customers/repository"
	customerservice "github.com/rakhshon-mirzoev/bank-core/internal/customers/service"
)

type repositories struct {
	accounts  *accountrepository.AccountRepository
	customers *customerrepository.CustomersRepository
}

func newRepositories(pool *pgxpool.Pool) repositories {
	return repositories{
		accounts:  accountrepository.NewAccountRepository(pool),
		customers: customerrepository.NewCustomersRepository(pool),
	}
}

type services struct {
	accounts  *accountservice.AccountService
	customers *customerservice.CustomerService
}

func newServices(repositories repositories) services {
	return services{
		accounts:  accountservice.NewAccountService(repositories.accounts),
		customers: customerservice.NewCustomerService(repositories.customers),
	}
}

type handlers struct {
	accounts  *accounthttp.AccountHandler
	customers *customershttp.CustomersHandler
}

func newHandlers(services services, logger *slog.Logger) handlers {
	return handlers{
		accounts:  accounthttp.NewAccountHandler(services.accounts, logger),
		customers: customershttp.NewCustomersHandler(services.customers, logger),
	}
}
