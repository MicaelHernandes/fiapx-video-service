package application

import (
	"context"

	"fiapx/video-service/internal/domain"
)

type ListVideos struct {
	repository VideoRepository
	cache      VideoListCache
}

func NewListVideos(repository VideoRepository, cache VideoListCache) *ListVideos {
	return &ListVideos{repository: repository, cache: cache}
}

func (uc *ListVideos) Execute(ctx context.Context, ownerID string) ([]domain.Video, error) {
	if videos, ok := uc.cache.Get(ctx, ownerID); ok {
		return videos, nil
	}

	videos, err := uc.repository.ListByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}

	uc.cache.Set(ctx, ownerID, videos)
	return videos, nil
}
