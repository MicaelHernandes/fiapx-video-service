package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	RabbitURL       string
	RedisAddr       string
	JWTSecret       string
	JWTIssuer       string
	MaxUploadBytes  int64
	CacheTTL        time.Duration
	OutboxInterval  time.Duration
	StorageEndpoint string
	StorageAccess   string
	StorageSecret   string
	StorageBucket   string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:        env("HTTP_ADDR", ":8080"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		RabbitURL:       os.Getenv("RABBITMQ_URL"),
		RedisAddr:       env("REDIS_ADDR", "localhost:6379"),
		JWTSecret:       os.Getenv("JWT_SECRET"),
		JWTIssuer:       env("JWT_ISSUER", "fiapx-web"),
		MaxUploadBytes:  int64(envInt("MAX_UPLOAD_MB", 1024)) << 20,
		CacheTTL:        time.Duration(envInt("CACHE_TTL_SECONDS", 30)) * time.Second,
		OutboxInterval:  time.Duration(envInt("OUTBOX_INTERVAL_MS", 500)) * time.Millisecond,
		StorageEndpoint: env("STORAGE_ENDPOINT", "localhost:9000"),
		StorageAccess:   os.Getenv("STORAGE_ACCESS_KEY"),
		StorageSecret:   os.Getenv("STORAGE_SECRET_KEY"),
		StorageBucket:   env("STORAGE_BUCKET", "fiapx-frames"),
	}
	for name, value := range map[string]string{
		"DATABASE_URL": cfg.DatabaseURL, "RABBITMQ_URL": cfg.RabbitURL, "JWT_SECRET": cfg.JWTSecret,
		"STORAGE_ACCESS_KEY": cfg.StorageAccess, "STORAGE_SECRET_KEY": cfg.StorageSecret,
	} {
		if value == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
