package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mjb-group/mjb-connect/internal/platform/config"
	"github.com/mjb-group/mjb-connect/internal/platform/database"
	httpserver "github.com/mjb-group/mjb-connect/internal/platform/http"
	"github.com/mjb-group/mjb-connect/internal/platform/logger"
	"github.com/mjb-group/mjb-connect/internal/openwa"
	redisclient "github.com/mjb-group/mjb-connect/internal/platform/redis"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := logger.New(cfg.LogLevel)

	startupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := database.Connect(startupCtx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal().Err(err).Msg("PostgreSQL connection failed")
	}
	defer db.Close()

	redis, err := redisclient.Connect(startupCtx, cfg.RedisURL)
	if err != nil {
		log.Fatal().Err(err).Msg("Redis connection failed")
	}
	defer redis.Close()

	var openWAClient *openwa.Client
	if cfg.OpenWABaseURL != "" {
		openWAClient = openwa.NewClient(cfg.OpenWABaseURL, cfg.OpenWAAPIKey)
	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpserver.NewRouter(db, redis, cfg.AppEnv == "production", openWAClient, cfg.OpenWAWebhookURL, cfg.OpenWAWebhookSecret),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	serverErrors := make(chan error, 1)

	go func() {
		log.Info().Str("port", cfg.Port).Msg("MJB Connect API starting")
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal().Err(err).Msg("HTTP server failed")
		}

	case <-ctx.Done():
		log.Info().Msg("Shutting down API server")

		shutdownCtx, shutdownCancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer shutdownCancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Error().Err(err).Msg("Graceful shutdown failed")
		}
	}

	log.Info().Msg("MJB Connect API stopped")
}
