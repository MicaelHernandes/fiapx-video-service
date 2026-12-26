package application

import (
	"context"
	"log/slog"
	"time"
)

type OutboxRelay struct {
	store     OutboxStore
	publisher EventPublisher
	batchSize int
	interval  time.Duration
}

func NewOutboxRelay(store OutboxStore, publisher EventPublisher, batchSize int, interval time.Duration) *OutboxRelay {
	return &OutboxRelay{store: store, publisher: publisher, batchSize: batchSize, interval: interval}
}

func (r *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		if _, err := r.PublishPending(ctx); err != nil {
			slog.Error("outbox relay failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *OutboxRelay) PublishPending(ctx context.Context) (int, error) {
	return r.store.ProcessPending(ctx, r.batchSize, func(event OutboxEvent) error {
		return r.publisher.Publish(ctx, event.RoutingKey, event.Payload)
	})
}
