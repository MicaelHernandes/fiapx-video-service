package application

import (
	"context"
	"io"
	"strings"

	"fiapx/video-service/internal/domain"
)

type ZipDownload struct {
	FileName string
	Content  io.ReadCloser
}

type DownloadZip struct {
	repository VideoRepository
	storage    ObjectStorage
}

func NewDownloadZip(repository VideoRepository, storage ObjectStorage) *DownloadZip {
	return &DownloadZip{repository: repository, storage: storage}
}

func (uc *DownloadZip) Execute(ctx context.Context, ownerID, videoID string) (*ZipDownload, error) {
	video, err := uc.repository.FindByID(ctx, videoID)
	if err != nil {
		return nil, err
	}
	if err := video.EnsureOwnedBy(ownerID); err != nil {
		return nil, domain.ErrVideoNotFound
	}
	if err := video.EnsureDownloadable(); err != nil {
		return nil, err
	}

	content, err := uc.storage.Get(ctx, video.ZipKey)
	if err != nil {
		return nil, err
	}
	return &ZipDownload{FileName: zipFileName(video.OriginalName), Content: content}, nil
}

func zipFileName(originalName string) string {
	if dot := strings.LastIndex(originalName, "."); dot > 0 {
		originalName = originalName[:dot]
	}
	return originalName + "_frames.zip"
}
