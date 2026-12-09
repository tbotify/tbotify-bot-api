package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"payment-service/internal/config"
	"payment-service/internal/database/repository"
	"payment-service/internal/grpcclients"
	"payment-service/internal/grpcserver"
	"payment-service/internal/handlers"
	"payment-service/internal/outbox"

	pb "common/proto/payment"

	"common/crypto"
	"common/database"

	"github.com/gorilla/mux"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
)

const expireInterval = time.Minute

func main() {
	if err := run(); err != nil {
		slog.Error("service stopped with error", "err", err)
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

	db, err := database.RegisterPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer db.Close()

	repo := repository.NewPaymentRepository(db)

	merchants, err := grpcclients.NewMerchantClient(cfg)
	if err != nil {
		return fmt.Errorf("merchant client: %w", err)
	}
	defer merchants.Close()

	router := mux.NewRouter()
	handlers.RegisterRobokassaHandlers(router, merchants, repo)

	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	creds, err := crypto.GetServerCreds(cfg.GRPCTLSCert, cfg.GRPCTLSKey, cfg.GRPCTLSCA)
	if err != nil {
		return fmt.Errorf("grpc tls: %w", err)
	}

	grpcLis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("grpc listen: %w", err)
	}

	grpcSrv := grpc.NewServer(
		grpc.Creds(creds),
		grpc.ChainUnaryInterceptor(
			crypto.RequireClient("bot"),
		),
	)
	pb.RegisterPaymentServiceServer(grpcSrv, grpcserver.NewPaymentServer(repo, merchants))

	relay, err := outbox.NewRelay(db, cfg.KafkaBrokers)
	if err != nil {
		return fmt.Errorf("kafka: %w", err)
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
		logger.Info("grpc listening", "addr", cfg.GRPCAddr)

		if err := grpcSrv.Serve(grpcLis); err != nil {
			return fmt.Errorf("grpc: %w", err)
		}

		return nil
	})

	g.Go(func() error { return relay.Run(gctx) })

	g.Go(func() error {
		t := time.NewTicker(expireInterval)
		defer t.Stop()

		for {
			select {
			case <-gctx.Done():
				return nil
			case now := <-t.C:
				n, err := repo.ExpirePending(gctx, now)
				if err != nil {
					logger.Error("expire pending orders", "err", err)
					continue
				}
				if n > 0 {
					logger.Info("orders expired", "count", n)
				}
			}
		}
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

		stopped := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(stopped)
		}()

		select {
		case <-stopped:
		case <-sctx.Done():
			grpcSrv.Stop()
			errs = append(errs, errors.New("grpc graceful stop timed out"))
		}

		return errors.Join(errs...)
	})

	err = g.Wait()
	logger.Info("stopped")
	return err
}
