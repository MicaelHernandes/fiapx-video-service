package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/config"
	"fiapx/video-service/internal/infrastructure/cache"
	"fiapx/video-service/internal/infrastructure/messaging"
	"fiapx/video-service/internal/infrastructure/postgres"
	"fiapx/video-service/internal/infrastructure/storage"
	"fiapx/video-service/internal/infrastructure/system"
	"fiapx/video-service/internal/interfaces/httpapi"
)

const statusQueue = "video-service.status"

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("video-service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	repository, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer repository.Close()
	if err := repository.Migrate(ctx); err != nil {
		return err
	}

	objectStorage, err := storage.NewS3Storage(ctx, storage.Config{
		Endpoint: cfg.StorageEndpoint, AccessKey: cfg.StorageAccess, SecretKey: cfg.StorageSecret, Bucket: cfg.StorageBucket,
	})
	if err != nil {
		return err
	}

	broker := messaging.NewBroker(cfg.RabbitURL)
	defer broker.Close()
	if err := broker.DeclareTopology(messaging.QueueSpec{
		Name:        statusQueue,
		RoutingKeys: []string{application.RoutingVideoProcessing, application.RoutingVideoProcessed, application.RoutingVideoFailed},
	}); err != nil {
		return err
	}

	listCache := cache.NewRedisVideoListCache(redis.NewClient(&redis.Options{Addr: cfg.RedisAddr}), cfg.CacheTTL)
	ids, clock := system.UUIDGenerator{}, system.UTCClock{}

	updateStatus := application.NewUpdateVideoStatus(repository, listCache, clock)
	go broker.Consume(ctx, statusQueue, 20, updateStatus.Handle)
	go application.NewOutboxRelay(repository, broker, 100, cfg.OutboxInterval).Run(ctx)

	handlers := httpapi.NewHandlers(
		application.NewUploadVideo(repository, objectStorage, listCache, ids, clock),
		application.NewListVideos(repository, listCache),
		application.NewDownloadZip(repository, objectStorage),
		cfg.MaxUploadBytes,
	)
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(handlers, httpapi.NewJWTAuthenticator(cfg.JWTSecret, cfg.JWTIssuer)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return serve(ctx, server)
}

func serve(ctx context.Context, server *http.Server) error {
	errs := make(chan error, 1)
	go func() {
		slog.Info("video-service listening", "addr", server.Addr)
		errs <- server.ListenAndServe()
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
