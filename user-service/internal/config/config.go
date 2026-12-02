package config

import (
	"errors"
	"log/slog"
	"time"

	"common/config"
)

type Config struct {
	LogLevel     slog.Level
	HTTPAddr     string
	GRPCAddr     string
	DatabaseURL  string
	KafkaBrokers []string

	GRPCTLSCert string
	GRPCTLSKey  string
	GRPCTLSCA   string

	ShutdownTimeout time.Duration
}

func LoadConfig() (Config, error) {
	r := &config.ConfigReader{}

	cfg := Config{
		LogLevel:     r.LogLevel("LOG_LEVEL", slog.LevelInfo),
		HTTPAddr:     r.Required("HTTP_ADDR"),
		GRPCAddr:     r.Required("GRPC_ADDR"),
		DatabaseURL:  r.Required("DATABASE_URL"),
		KafkaBrokers: r.List("KAFKA_BROKERS"),

		GRPCTLSCert: r.Required("GRPC_TLS_CERT"),
		GRPCTLSKey:  r.Required("GRPC_TLS_KEY"),
		GRPCTLSCA:   r.Required("GRPC_TLS_CA"),

		ShutdownTimeout: r.Duration("SHUTDOWN_TIMEOUT", 20*time.Second),
	}

	if err := errors.Join(r.Errs...); err != nil {
		return Config{}, err
	}

	return cfg, nil
}
