package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"fiapx/video-service/internal/domain"
)

type UpdateVideoStatus struct {
	repository VideoRepository
	cache      VideoListCache
	clock      Clock
}

func NewUpdateVideoStatus(repository VideoRepository, cache VideoListCache, clock Clock) *UpdateVideoStatus {
	return &UpdateVideoStatus{repository: repository, cache: cache, clock: clock}
}

func (uc *UpdateVideoStatus) Handle(ctx context.Context, routingKey string, payload []byte) error {
	var event VideoStatusChanged
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode %s: %w", routingKey, err)
	}

	video, err := uc.repository.FindByID(ctx, event.VideoID)
	if err != nil {
		return err
	}

	if err := uc.apply(video, routingKey, event); err != nil {
		if errors.Is(err, domain.ErrInvalidTransition) {
			slog.Warn("ignoring out of order event", "video_id", video.ID, "status", video.Status, "event", routingKey)
			return nil
		}
		return err
	}

	if err := uc.repository.Update(ctx, video); err != nil {
		return err
	}
	uc.cache.Invalidate(ctx, video.Owner.ID)
	return nil
}

func (uc *UpdateVideoStatus) apply(video *domain.Video, routingKey string, event VideoStatusChanged) error {
	now := uc.clock.Now()
	switch routingKey {
	case RoutingVideoProcessing:
		return video.StartProcessing(now)
	case RoutingVideoProcessed:
		return video.Complete(event.ZipKey, event.FrameCount, now)
	case RoutingVideoFailed:
		return video.Fail(event.Reason, now)
	default:
		return fmt.Errorf("unknown routing key %q", routingKey)
	}
}
