package pgtest

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/rakhshon-mirzoev/bank-core/migrations"
)

type Env struct {
	AppDSN      string
	MigratorDSN string
	terminate   func(context.Context) error
}

const (
	dbName                     = "bank_core_test"
	migratorUser, migratorPass = "bank_migrator", "migrator"
	appUser, appPass           = "bank_app", "app"
)

func Start(ctx context.Context) (*Env, error) {
	ctr, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		tcpostgres.WithInitScripts(initScriptPath()),
		testcontainers.WithEnv(map[string]string{
			"MIGRATOR_DB_USER": migratorUser, "MIGRATOR_DB_PASSWORD": migratorPass,
			"APP_DB_USER": appUser, "APP_DB_PASSWORD": appPass,
			"APP_DB_NAME": dbName,
		}),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, fmt.Errorf("start postgres container: %w", err)
	}

	ok := false
	defer func() {
		if !ok {
			_ = ctr.Terminate(context.WithoutCancel(ctx))
		}
	}()

	host, err := ctr.Host(ctx)
	if err != nil {
		return nil, fmt.Errorf("container host: %w", err)
	}
	port, err := ctr.MappedPort(ctx, "5432/tcp")
	if err != nil {
		return nil, fmt.Errorf("container port: %w", err)
	}

	appDSN := dsn(appUser, appPass, host, port.Port())
	migratorDSN := dsn(migratorUser, migratorPass, host, port.Port())

	db, err := sql.Open("pgx", migratorDSN)
	if err != nil {
		return nil, fmt.Errorf("open migrator db: %w", err)
	}
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return nil, fmt.Errorf("goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	ok = true
	return &Env{
		AppDSN:      appDSN,
		MigratorDSN: migratorDSN,
		terminate: func(ctx context.Context) error {
			return ctr.Terminate(ctx)
		},
	}, nil
}

func dsn(user, pass, host, port string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     net.JoinHostPort(host, port),
		Path:     dbName,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func initScriptPath() string {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	return filepath.Join(root, "deployments", "postgres", "init.sh")
}

func (e *Env) Close(ctx context.Context) error {
	return e.terminate(ctx)
}

func NewPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
