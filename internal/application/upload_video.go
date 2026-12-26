package application

import (
	"context"
	"fmt"
	"io"

	"fiapx/video-service/internal/domain"
)

type UploadVideoInput struct {
	Owner        domain.Owner
	OriginalName string
	ContentType  string
	Size         int64
	Content      io.Reader
}

type UploadVideo struct {
	repository VideoRepository
	storage    ObjectStorage
	cache      VideoListCache
	ids        IDGenerator
	clock      Clock
}

func NewUploadVideo(repository VideoRepository, storage ObjectStorage, cache VideoListCache, ids IDGenerator, clock Clock) *UploadVideo {
	return &UploadVideo{repository: repository, storage: storage, cache: cache, ids: ids, clock: clock}
}

func (uc *UploadVideo) Execute(ctx context.Context, input UploadVideoInput) (*domain.Video, error) {
	now := uc.clock.Now()
	video, err := domain.NewVideo(uc.ids.NewID(), input.Owner, input.OriginalName, now)
	if err != nil {
		return nil, err
	}

	if err := uc.storage.Put(ctx, video.ObjectKey, input.Content, input.Size, input.ContentType); err != nil {
		return nil, fmt.Errorf("store video: %w", err)
	}

	event, err := newOutboxEvent(uc.ids.NewID(), RoutingVideoUploaded, VideoUploaded{
		EventID:      uc.ids.NewID(),
		VideoID:      video.ID,
		UserID:       video.Owner.ID,
		UserEmail:    video.Owner.Email,
		OriginalName: video.OriginalName,
		ObjectKey:    video.ObjectKey,
		OccurredAt:   now,
	}, now)
	if err != nil {
		return nil, err
	}

	if err := uc.repository.CreateWithEvent(ctx, video, event); err != nil {
		_ = uc.storage.Delete(ctx, video.ObjectKey)
		return nil, fmt.Errorf("persist video: %w", err)
	}

	uc.cache.Invalidate(ctx, video.Owner.ID)
	return video, nil
}
