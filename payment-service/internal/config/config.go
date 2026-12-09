package config

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"common/config"
	"common/robokassa"
)

const DefaultRobokassaURL = "https://auth.robokassa.ru/Merchant/Index.aspx"

type Config struct {
	LogLevel        slog.Level
	HTTPAddr        string
	GRPCAddr        string
	DatabaseURL     string
	KafkaBrokers    []string
	ShutdownTimeout time.Duration

	GRPCTLSCert string
	GRPCTLSKey  string
	GRPCTLSCA   string

	MerchantGRPCAddr string
	MerchantCacheTTL time.Duration

	RobokassaBaseURL   string
	RobokassaAlgorithm robokassa.Algorithm
	RobokassaTest      bool
}

func LoadConfig() (Config, error) {
	r := &config.ConfigReader{}

	cfg := Config{
		LogLevel:        r.LogLevel("LOG_LEVEL", slog.LevelInfo),
		HTTPAddr:        r.Required("HTTP_ADDR"),
		GRPCAddr:        r.Required("GRPC_ADDR"),
		DatabaseURL:     r.Required("DATABASE_URL"),
		KafkaBrokers:    r.List("KAFKA_BROKERS"),
		ShutdownTimeout: r.Duration("SHUTDOWN_TIMEOUT", 20*time.Second),

		GRPCTLSCert: r.Required("GRPC_TLS_CERT"),
		GRPCTLSKey:  r.Required("GRPC_TLS_KEY"),
		GRPCTLSCA:   r.Required("GRPC_TLS_CA"),

		MerchantGRPCAddr: r.Required("MERCHANT_GRPC_ADDR"),
		MerchantCacheTTL: r.Duration("MERCHANT_CACHE_TTL", 30*time.Second),

		RobokassaBaseURL: r.Str("ROBOKASSA_BASE_URL", DefaultRobokassaURL),
	}

	switch algo := robokassa.Algorithm(strings.ToLower(r.Str("ROBOKASSA_ALGORITHM", "md5"))); algo {
	case robokassa.MD5, robokassa.SHA1, robokassa.SHA256, robokassa.SHA384, robokassa.SHA512:
		cfg.RobokassaAlgorithm = algo
	default:
		r.Fail("ROBOKASSA_ALGORITHM: unknown algorithm %q (md5|sha1|sha256|sha384|sha512)", string(algo))
	}

	test, err := strconv.ParseBool(r.Str("ROBOKASSA_TEST", "false"))
	if err != nil {
		r.Fail("ROBOKASSA_TEST: invalid boolean")
	}
	cfg.RobokassaTest = test

	if err := errors.Join(r.Errs...); err != nil {
		return Config{}, err
	}

	return cfg, nil
}
