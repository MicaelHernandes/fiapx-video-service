package cache

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"fiapx/video-service/internal/domain"
)

type RedisVideoListCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisVideoListCache(client *redis.Client, ttl time.Duration) *RedisVideoListCache {
	return &RedisVideoListCache{client: client, ttl: ttl}
}

func key(ownerID string) string { return "videos:owner:" + ownerID }

func (c *RedisVideoListCache) Get(ctx context.Context, ownerID string) ([]domain.Video, bool) {
	raw, err := c.client.Get(ctx, key(ownerID)).Bytes()
	if err != nil {
		return nil, false
	}
	var videos []domain.Video
	if err := json.Unmarshal(raw, &videos); err != nil {
		return nil, false
	}
	return videos, true
}

func (c *RedisVideoListCache) Set(ctx context.Context, ownerID string, videos []domain.Video) {
	raw, err := json.Marshal(videos)
	if err != nil {
		return
	}
	if err := c.client.Set(ctx, key(ownerID), raw, c.ttl).Err(); err != nil {
		slog.Warn("cache set failed", "error", err)
	}
}

func (c *RedisVideoListCache) Invalidate(ctx context.Context, ownerID string) {
	if err := c.client.Del(ctx, key(ownerID)).Err(); err != nil {
		slog.Warn("cache invalidate failed", "error", err)
	}
}
