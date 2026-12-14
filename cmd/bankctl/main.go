// bankctl — служебные команды, которых нет и не должно быть в HTTP API.
//
//	go run ./cmd/bankctl create-admin -email admin@bank.tj
//
// Пароль читается из терминала без эха (или строкой из stdin, если это не терминал).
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

	"golang.org/x/term"

	"github.com/rakhshon-mirzoev/bank-core/internal/config"
	customerrepository "github.com/rakhshon-mirzoev/bank-core/internal/customers/repository"
	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	userrepository "github.com/rakhshon-mirzoev/bank-core/internal/users/repository"
	userservice "github.com/rakhshon-mirzoev/bank-core/internal/users/service"
)

const usage = "usage: bankctl create-admin -email <email> [-config ./api.toml]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "create-admin" {
		return errors.New(usage)
	}

	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	email := fs.String("email", "", "admin email")
	configPath := fs.String("config", "./api.toml", "path to config")
	if err := fs.Parse(args[1:]); err != nil {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	db := cfg.DB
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
		return fmt.Errorf("connect: %w", err)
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
