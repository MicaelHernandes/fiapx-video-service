package application

import (
	"encoding/json"
	"time"
)

const (
	RoutingVideoUploaded   = "video.uploaded"
	RoutingVideoProcessing = "video.processing"
	RoutingVideoProcessed  = "video.processed"
	RoutingVideoFailed     = "video.failed"
)

type OutboxEvent struct {
	ID         string
	RoutingKey string
	Payload    []byte
	CreatedAt  time.Time
}

type VideoUploaded struct {
	EventID      string    `json:"event_id"`
	VideoID      string    `json:"video_id"`
	UserID       string    `json:"user_id"`
	UserEmail    string    `json:"user_email"`
	OriginalName string    `json:"original_name"`
	ObjectKey    string    `json:"object_key"`
	OccurredAt   time.Time `json:"occurred_at"`
}

type VideoStatusChanged struct {
	EventID    string    `json:"event_id"`
	VideoID    string    `json:"video_id"`
	ZipKey     string    `json:"zip_key,omitempty"`
	FrameCount int       `json:"frame_count,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

func newOutboxEvent(id, routingKey string, payload any, now time.Time) (OutboxEvent, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return OutboxEvent{}, err
	}
	return OutboxEvent{ID: id, RoutingKey: routingKey, Payload: body, CreatedAt: now}, nil
}
