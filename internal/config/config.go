package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/joho/godotenv"
)

type Config struct {
	Port     string      `toml:"port"`
	LogLevel slog.Level  `toml:"log_level"`
	DB       DBConfig    `toml:"db"`
	Auth     AuthConfig  `toml:"auth"`
	Kafka    KafkaConfig `toml:"kafka"`
}

type KafkaConfig struct {
	Brokers        []string `toml:"brokers"`
	TransfersTopic string   `toml:"transfers_topic"`
}

type AuthConfig struct {
	Issuer     string        `toml:"issuer"`
	Audience   string        `toml:"audience"`
	AccessTTL  time.Duration `toml:"access_ttl"`
	RefreshTTL time.Duration `toml:"refresh_ttl"`

	JWTSecret []byte `toml:"-"`
}

type DBConfig struct {
	Host     string `toml:"host"`
	Port     string `toml:"port"`
	Name     string `toml:"name"`
	SSLMode  string `toml:"ssl_mode"`
	TimeZone string `toml:"time_zone"`
	AppName  string `toml:"app_name"`

	MaxConns          int32         `toml:"max_conns"`
	MinConns          int32         `toml:"min_conns"`
	MaxConnLifetime   time.Duration `toml:"max_conn_lifetime"`
	MaxConnIdleTime   time.Duration `toml:"max_conn_idle_time"`
	HealthCheckPeriod time.Duration `toml:"health_check_period"`
	ConnectTimeout    time.Duration `toml:"connect_timeout"`

	StatementTimeout       time.Duration `toml:"statement_timeout"`
	LockTimeout            time.Duration `toml:"lock_timeout"`
	IdleInTxSessionTimeout time.Duration `toml:"idle_in_tx_session_timeout"`

	User     string `toml:"-"`
	Password string `toml:"-"`
}

func defaults() Config {
	return Config{
		Port:     ":8081",
		LogLevel: slog.LevelInfo,
		DB: DBConfig{
			Port:                   "5432",
			SSLMode:                "verify-full",
			TimeZone:               "UTC",
			AppName:                "bank-core-api",
			MaxConns:               10,
			MinConns:               2,
			MaxConnLifetime:        time.Hour,
			MaxConnIdleTime:        15 * time.Minute,
			HealthCheckPeriod:      30 * time.Second,
			ConnectTimeout:         5 * time.Second,
			StatementTimeout:       5 * time.Second,
			LockTimeout:            2 * time.Second,
			IdleInTxSessionTimeout: 10 * time.Second,
		},
		Auth: AuthConfig{
			Issuer:     "bank-core",
			Audience:   "bank-core-api",
			AccessTTL:  15 * time.Minute,
			RefreshTTL: 30 * 24 * time.Hour,
		},
	}
}

func LoadConfig(path string) (Config, error) {
	LoadEnv()

	cfg := defaults()

	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("decode %s: %w", path, err)
	}

	cfg.applyEnv()

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func (c *Config) applyEnv() {
	c.DB.User = os.Getenv("DB_USER")
	c.DB.Password = os.Getenv("DB_PASSWORD")
	c.Auth.JWTSecret = []byte(os.Getenv("JWT_SECRET"))
}

func (c *Config) validate() error {
	var errs []error
	db := c.DB

	if db.User == "" {
		errs = append(errs, errors.New("DB_USER is required"))
	}
	if db.Password == "" {
		errs = append(errs, errors.New("DB_PASSWORD is required"))
	}
	if db.Host == "" {
		errs = append(errs, errors.New("db.host is required"))
	}
	if db.Name == "" {
		errs = append(errs, errors.New("db.name is required"))
	}
	if db.MaxConns <= 0 {
		errs = append(errs, errors.New("db.max_conns must be > 0"))
	}
	if db.MinConns < 0 || db.MinConns > db.MaxConns {
		errs = append(errs, errors.New("db.min_conns must be in [0, max_conns]"))
	}
	if db.ConnectTimeout <= 0 {
		errs = append(errs, errors.New("db.connect_timeout must be > 0"))
	}

	if len(c.Auth.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if c.Auth.AccessTTL <= 0 || c.Auth.RefreshTTL <= c.Auth.AccessTTL {
		errs = append(errs, errors.New("auth: need 0 < access_ttl < refresh_ttl"))
	}

	if len(c.Kafka.Brokers) == 0 {
		errs = append(errs, errors.New("kafka: brokers are required"))
	}

	if c.Kafka.TransfersTopic == "" {
		errs = append(errs, errors.New("kafka: transfers_topic is required"))
	}

	return errors.Join(errs...)
}

func LoadEnv() {
	_ = godotenv.Load()
}
