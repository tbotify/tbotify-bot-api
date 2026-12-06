package config

import (
	"common/config"
	"errors"
	"log/slog"
	"time"
)

type Config struct {
	LogLevel        slog.Level
	HTTPAddr        string
	ShutdownTimeout time.Duration

	JWTSecret string

	MerchantServiceURL string
	UserServiceURL     string
	AuthServiceURL     string
	PaymentServiceURL  string
}

func LoadConfig() (Config, error) {
	r := &config.ConfigReader{}

	cfg := Config{
		LogLevel:        r.LogLevel("LOG_LEVEL", slog.LevelInfo),
		HTTPAddr:        r.Str("HTTP_ADDR", ":8080"),
		ShutdownTimeout: r.Duration("SHUTDOWN_TIMEOUT", 20*time.Second),

		JWTSecret: r.Required("JWT_SECRET"),

		MerchantServiceURL: r.Required("MERCHANT_SERVICE_URL"),
		UserServiceURL:     r.Required("USER_SERVICE_URL"),
		AuthServiceURL:     r.Required("AUTH_SERVICE_URL"),
		PaymentServiceURL:  r.Required("PAYMENT_SERVICE_URL"),
	}

	if err := errors.Join(r.Errs...); err != nil {
		return Config{}, err
	}

	return cfg, nil
}
