package config

import (
	"errors"
	"log/slog"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/joho/godotenv"
)

type Config struct {
	Port     string     `toml:"port"`
	DBHost   string     `toml:"db_host"`
	DBName   string     `toml:"db_name"`
	DBPort   string     `toml:"db_port"`
	SSLMode  string     `toml:"ssl_mode"`
	TimeZone string     `toml:"time_zone"`
	LogLevel slog.Level `toml:"log_level"`

	Password string
	User     string
}

func LoadConfig(path string) (Config, error) {
	LoadEnv()

	var cfg Config

	if err := cfg.applyEnv(); err != nil {
		return Config{}, err
	}

	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyEnv() error {
	c.Password = os.Getenv("DB_PASSWORD")
	if c.Password == "" {
		return errors.New("DB password is required")
	}
	c.User = os.Getenv("DB_USER")
	if c.User == "" {
		return errors.New("DB user is required")
	}
	return nil
}

func LoadEnv() {
	_ = godotenv.Load()
}
