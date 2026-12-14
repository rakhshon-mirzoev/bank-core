package postgres

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Host     string
	Port     string
	Name     string
	User     string
	Password string
	SslMode  string
	TimeZone string
	AppName  string

	MaxConns          int32
	MinConns          int32
	MaxConnLifeTime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	ConnectTimeout    time.Duration

	StatementTimeout       time.Duration
	LockTimeout            time.Duration
	IdleInTxSessionTimeout time.Duration
}

const defaultConnectTimeout = 5 * time.Second

func NewPool(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.dsn())
	if err != nil {
		return nil, fmt.Errorf("parse pool cfg: %w", err)
	}

	// Нулевое значение = оставить значение pgx по умолчанию.
	// Важно: HealthCheckPeriod = 0 роняет pgx в panic (time.NewTicker с нулевым интервалом).
	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifeTime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifeTime
		poolCfg.MaxConnLifetimeJitter = cfg.MaxConnLifeTime / 10
	}
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	}
	if cfg.HealthCheckPeriod > 0 {
		poolCfg.HealthCheckPeriod = cfg.HealthCheckPeriod
	}
	connectTimeout := cfg.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = defaultConnectTimeout
	}
	poolCfg.ConnConfig.ConnectTimeout = connectTimeout

	params := poolCfg.ConnConfig.RuntimeParams
	params["timezone"] = cfg.TimeZone
	params["application_name"] = cfg.AppName
	setDuration(params, "statement_timeout", cfg.StatementTimeout)
	setDuration(params, "lock_timeout", cfg.LockTimeout)
	setDuration(params, "idle_in_transaction_session_timeout", cfg.IdleInTxSessionTimeout)

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	poolCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	if err := pool.Ping(poolCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping %s: %w", cfg.redactedDSN(), err)
	}

	return pool, nil
}

func (c Config) redactedDSN() string { return c.url().Redacted() }

func (c Config) dsn() string { return c.url().String() }

func (c Config) url() *url.URL {
	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(c.Host, c.Port),
		User:   url.UserPassword(c.User, c.Password),
		Path:   c.Name,
	}
	q := u.Query()
	q.Set("sslmode", c.SslMode)
	u.RawQuery = q.Encode()
	return u
}

func setDuration(params map[string]string, key string, d time.Duration) {
	if d > 0 {
		params[key] = strconv.FormatInt(d.Microseconds(), 10)
	}
}
