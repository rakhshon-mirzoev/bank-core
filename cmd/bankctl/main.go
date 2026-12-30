package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/rakhshon-mirzoev/bank-core/internal/config"
	customerrepository "github.com/rakhshon-mirzoev/bank-core/internal/customers/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	ledgerrepository "github.com/rakhshon-mirzoev/bank-core/internal/ledger/repository"
	ledgerservice "github.com/rakhshon-mirzoev/bank-core/internal/ledger/service"
	userrepository "github.com/rakhshon-mirzoev/bank-core/internal/users/repository"
	userservice "github.com/rakhshon-mirzoev/bank-core/internal/users/service"
)

const usage = `usage:
  bankctl create-admin -email <email> [-config ./api.toml]
  bankctl reconcile [-config ./api.toml]`

const reconcileTimeout = 10 * time.Minute

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "create-admin":
		return createAdmin(ctx, args[1:])
	case "reconcile":
		return reconcile(ctx, args[1:])
	default:
		return errors.New(usage)
	}
}

func createAdmin(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	email := fs.String("email", "", "admin email")
	configPath := fs.String("config", "./api.toml", "path to config")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" {
		return errors.New(usage)
	}

	password, err := readPassword()
	if err != nil {
		return err
	}

	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	pool, err := connect(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer pool.Close()

	users := userservice.NewUserService(
		userrepository.NewUserRepository(pool),
		customerrepository.NewCustomersRepository(pool),
		postgres.NewTxManager(pool),
	)

	admin, err := users.CreateAdmin(ctx, strings.TrimSpace(*email), password)
	if err != nil {
		return err
	}
	fmt.Printf("admin created: id=%d email=%s\n", admin.ID, admin.Email)
	return nil
}

func reconcile(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("reconcile", flag.ContinueOnError)
	configPath := fs.String("config", "./api.toml", "path to config")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	cfg.DB.StatementTimeout = reconcileTimeout
	pool, err := connect(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer pool.Close()

	report, err := ledgerservice.NewReconcileService(ledgerrepository.NewLedgerRepository(pool)).Reconcile(ctx)
	if err != nil {
		return err
	}
	for _, m := range report.Mismatches {
		fmt.Printf("account %d: balance=%d posted=%d\n", m.AccountID, m.BalanceMinor, m.PostedMinor)
	}
	for _, id := range report.BrokenOperations {
		fmt.Printf("operation %d: entries do not match\n", id)
	}
	for _, currency := range report.UnbalancedCurrencies {
		fmt.Printf("currency %s: debit and credit do not match\n", currency)
	}
	if !report.OK() {
		return fmt.Errorf("reconciliation failed: %d accounts, %d operations, %d currencies",
			len(report.Mismatches), len(report.BrokenOperations), len(report.UnbalancedCurrencies))
	}
	fmt.Println("reconciliation ok")
	return nil
}

func connect(ctx context.Context, db config.DBConfig) (*pgxpool.Pool, error) {
	pool, err := postgres.NewPool(ctx, postgres.Config{
		Host:                   db.Host,
		Port:                   db.Port,
		Name:                   db.Name,
		User:                   db.User,
		Password:               db.Password,
		SslMode:                db.SSLMode,
		TimeZone:               db.TimeZone,
		AppName:                "bankctl",
		MaxConns:               1,
		HealthCheckPeriod:      db.HealthCheckPeriod,
		ConnectTimeout:         db.ConnectTimeout,
		StatementTimeout:       db.StatementTimeout,
		LockTimeout:            db.LockTimeout,
		IdleInTxSessionTimeout: db.IdleInTxSessionTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	return pool, nil
}

func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("read password: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), nil
	}

	fmt.Fprint(os.Stderr, "password: ")
	first, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	fmt.Fprint(os.Stderr, "repeat password: ")
	second, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	if string(first) != string(second) {
		return "", errors.New("passwords do not match")
	}
	return string(first), nil
}
