package domain

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
)

type Status string

const (
	StatusPending    Status = "PENDING"
	StatusProcessing Status = "PROCESSING"
	StatusDone       Status = "DONE"
	StatusFailed     Status = "FAILED"
)

var (
	ErrInvalidTransition  = errors.New("invalid status transition")
	ErrUnsupportedFormat  = errors.New("unsupported video format")
	ErrVideoNotFound      = errors.New("video not found")
	ErrVideoNotReady      = errors.New("video is not ready for download")
	ErrMissingOwner       = errors.New("video owner is required")
	ErrForbidden          = errors.New("video belongs to another user")
	supportedVideoFormats = map[string]bool{
		".mp4": true, ".avi": true, ".mov": true, ".mkv": true,
		".wmv": true, ".flv": true, ".webm": true,
	}
)

type Owner struct {
	ID    string
	Email string
}

type Video struct {
	ID            string
	Owner         Owner
	OriginalName  string
	ObjectKey     string
	ZipKey        string
	FrameCount    int
	Status        Status
	FailureReason string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func NewVideo(id string, owner Owner, originalName string, now time.Time) (*Video, error) {
	if owner.ID == "" {
		return nil, ErrMissingOwner
	}
	name := filepath.Base(originalName)
	if !IsSupportedFormat(name) {
		return nil, ErrUnsupportedFormat
	}
	return &Video{
		ID:           id,
		Owner:        owner,
		OriginalName: name,
		ObjectKey:    "uploads/" + owner.ID + "/" + id + "/" + name,
		Status:       StatusPending,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

func IsSupportedFormat(name string) bool {
	return supportedVideoFormats[strings.ToLower(filepath.Ext(name))]
}

func (v *Video) StartProcessing(now time.Time) error {
	if v.Status != StatusPending {
		return ErrInvalidTransition
	}
	v.Status = StatusProcessing
	v.UpdatedAt = now
	return nil
}

func (v *Video) Complete(zipKey string, frameCount int, now time.Time) error {
	if v.IsFinished() {
		return ErrInvalidTransition
	}
	v.Status = StatusDone
	v.ZipKey = zipKey
	v.FrameCount = frameCount
	v.UpdatedAt = now
	return nil
}

func (v *Video) Fail(reason string, now time.Time) error {
	if v.IsFinished() {
		return ErrInvalidTransition
	}
	v.Status = StatusFailed
	v.FailureReason = reason
	v.UpdatedAt = now
	return nil
}

func (v *Video) IsFinished() bool {
	return v.Status == StatusDone || v.Status == StatusFailed
}

func (v *Video) EnsureOwnedBy(userID string) error {
	if v.Owner.ID != userID {
		return ErrForbidden
	}
	return nil
}

func (v *Video) EnsureDownloadable() error {
	if v.Status != StatusDone {
		return ErrVideoNotReady
	}
	return nil
}
