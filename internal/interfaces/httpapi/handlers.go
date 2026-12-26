package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"time"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/domain"
)

const uploadField = "videos"

type VideoUploader interface {
	Execute(ctx context.Context, input application.UploadVideoInput) (*domain.Video, error)
}

type VideoLister interface {
	Execute(ctx context.Context, ownerID string) ([]domain.Video, error)
}

type ZipDownloader interface {
	Execute(ctx context.Context, ownerID, videoID string) (*application.ZipDownload, error)
}

type Handlers struct {
	upload        VideoUploader
	list          VideoLister
	download      ZipDownloader
	maxUploadSize int64
}

func NewHandlers(upload VideoUploader, list VideoLister, download ZipDownloader, maxUploadSize int64) *Handlers {
	return &Handlers{upload: upload, list: list, download: download, maxUploadSize: maxUploadSize}
}

type videoResponse struct {
	ID            string    `json:"id"`
	OriginalName  string    `json:"original_name"`
	Status        string    `json:"status"`
	FrameCount    int       `json:"frame_count"`
	FailureReason string    `json:"failure_reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func toResponse(v domain.Video) videoResponse {
	return videoResponse{
		ID:            v.ID,
		OriginalName:  v.OriginalName,
		Status:        string(v.Status),
		FrameCount:    v.FrameCount,
		FailureReason: v.FailureReason,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
}

func (h *Handlers) Upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, h.maxUploadSize)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form or file too large")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	files := r.MultipartForm.File[uploadField]
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "at least one file is required in field \"videos\"")
		return
	}

	owner := ownerFrom(r.Context())
	created := make([]videoResponse, 0, len(files))
	for _, header := range files {
		video, err := h.uploadOne(r.Context(), owner, header)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		created = append(created, toResponse(*video))
	}
	writeJSON(w, http.StatusAccepted, created)
}

func (h *Handlers) uploadOne(ctx context.Context, owner domain.Owner, header *multipart.FileHeader) (*domain.Video, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	return h.upload.Execute(ctx, application.UploadVideoInput{
		Owner:        owner,
		OriginalName: header.Filename,
		ContentType:  header.Header.Get("Content-Type"),
		Size:         header.Size,
		Content:      file,
	})
}

func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	videos, err := h.list.Execute(r.Context(), ownerFrom(r.Context()).ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	response := make([]videoResponse, 0, len(videos))
	for _, v := range videos {
		response = append(response, toResponse(v))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handlers) Download(w http.ResponseWriter, r *http.Request) {
	download, err := h.download.Execute(r.Context(), ownerFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	defer func() { _ = download.Content.Close() }()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+download.FileName+`"`)
	if _, err := io.Copy(w, download.Content); err != nil {
		slog.Error("stream zip", "error", err)
	}
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrUnsupportedFormat), errors.Is(err, domain.ErrMissingOwner):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, domain.ErrVideoNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrVideoNotReady):
		writeError(w, http.StatusConflict, err.Error())
	default:
		slog.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
