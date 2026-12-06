package main

import (
	"api-gateway/internal/config"
	"api-gateway/internal/proxy"
	"api-gateway/internal/utils"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api gateway stopped with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadConfig()

	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	router := proxy.NewRouter()
	serviceProvider := utils.ServiceProvider{}

	loadServices(router, &serviceProvider, &cfg)

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router.Handler(cfg.JWTSecret),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		logger.Info("http listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http: %w", err)
		}
		return nil
	})

	g.Go(func() error {
		<-gctx.Done()
		logger.Info("shutting down")

		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()

		var errs []error
		if err := httpSrv.Shutdown(sctx); err != nil {
			errs = append(errs, fmt.Errorf("http shutdown: %w", err))
			_ = httpSrv.Close()
		}

		return errors.Join(errs...)
	})

	err = g.Wait()
	logger.Info("stopped")
	return err
}

func loadServices(router *proxy.Router, serviceProvider *utils.ServiceProvider, cfg *config.Config) {
	serviceProvider.RegisterService(utils.Service{
		Name:  "merchant-service",
		Alias: "/api/merchants",
		URL:   cfg.MerchantServiceURL,
	}, router)

	serviceProvider.RegisterService(utils.Service{
		Name:  "user-service",
		Alias: "/api/users",
		URL:   cfg.UserServiceURL,
	}, router)

	serviceProvider.RegisterService(utils.Service{
		Name:  "auth-service",
		Alias: "/api/auth",
		URL:   cfg.AuthServiceURL,
	}, router)

	serviceProvider.RegisterService(utils.Service{
		Name:  "payment-service",
		Alias: "/api/payment",
		URL:   cfg.PaymentServiceURL,
	}, router)
}
