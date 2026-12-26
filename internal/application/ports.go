package application

import (
	"context"
	"io"
	"time"

	"fiapx/video-service/internal/domain"
)

type VideoRepository interface {
	CreateWithEvent(ctx context.Context, video *domain.Video, event OutboxEvent) error
	FindByID(ctx context.Context, id string) (*domain.Video, error)
	ListByOwner(ctx context.Context, ownerID string) ([]domain.Video, error)
	Update(ctx context.Context, video *domain.Video) error
}

type OutboxStore interface {
	ProcessPending(ctx context.Context, limit int, handle func(OutboxEvent) error) (int, error)
}

type ObjectStorage interface {
	Put(ctx context.Context, key string, content io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

type VideoListCache interface {
	Get(ctx context.Context, ownerID string) ([]domain.Video, bool)
	Set(ctx context.Context, ownerID string, videos []domain.Video)
	Invalidate(ctx context.Context, ownerID string)
}

type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, payload []byte) error
}

type IDGenerator interface {
	NewID() string
}

type Clock interface {
	Now() time.Time
}
