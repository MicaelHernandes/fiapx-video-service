package domain

import (
	"errors"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

func newPendingVideo(t *testing.T) *Video {
	t.Helper()
	v, err := NewVideo("v1", Owner{ID: "u1", Email: "u1@fiapx.local"}, "clip.MP4", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return v
}

func TestNewVideo(t *testing.T) {
	v := newPendingVideo(t)

	if v.Status != StatusPending {
		t.Errorf("status = %s, want PENDING", v.Status)
	}
	if v.ObjectKey != "uploads/u1/v1/clip.MP4" {
		t.Errorf("object key = %s", v.ObjectKey)
	}
}

func TestNewVideoStripsDirectories(t *testing.T) {
	v, err := NewVideo("v1", Owner{ID: "u1"}, "../../etc/clip.mp4", now)
	if err != nil {
		t.Fatal(err)
	}
	if v.OriginalName != "clip.mp4" {
		t.Errorf("original name = %s", v.OriginalName)
	}
}

func TestNewVideoRejectsInvalidInput(t *testing.T) {
	cases := map[string]struct {
		owner Owner
		name  string
		want  error
	}{
		"missing owner":      {Owner{}, "a.mp4", ErrMissingOwner},
		"unsupported format": {Owner{ID: "u1"}, "a.txt", ErrUnsupportedFormat},
		"no extension":       {Owner{ID: "u1"}, "video", ErrUnsupportedFormat},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewVideo("v1", tc.owner, tc.name, now); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestHappyPathTransitions(t *testing.T) {
	v := newPendingVideo(t)

	if err := v.StartProcessing(now); err != nil {
		t.Fatal(err)
	}
	if err := v.Complete("zips/v1.zip", 42, now); err != nil {
		t.Fatal(err)
	}
	if v.Status != StatusDone || v.FrameCount != 42 || v.ZipKey != "zips/v1.zip" {
		t.Errorf("unexpected video state: %+v", v)
	}
	if err := v.EnsureDownloadable(); err != nil {
		t.Errorf("done video should be downloadable: %v", err)
	}
}

func TestFailFromPendingAndProcessing(t *testing.T) {
	pending := newPendingVideo(t)
	if err := pending.Fail("boom", now); err != nil || pending.Status != StatusFailed {
		t.Errorf("pending should fail: %v", err)
	}

	processing := newPendingVideo(t)
	_ = processing.StartProcessing(now)
	if err := processing.Fail("boom", now); err != nil || processing.FailureReason != "boom" {
		t.Errorf("processing should fail: %v", err)
	}
}

func TestFinishedVideosRejectTransitions(t *testing.T) {
	v := newPendingVideo(t)
	_ = v.Complete("z", 1, now)

	if err := v.Fail("late", now); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("fail after done: %v", err)
	}
	if err := v.Complete("z", 1, now); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("complete after done: %v", err)
	}
	if err := v.StartProcessing(now); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("start after done: %v", err)
	}
}

func TestOwnershipAndDownloadRules(t *testing.T) {
	v := newPendingVideo(t)

	if err := v.EnsureOwnedBy("u1"); err != nil {
		t.Errorf("owner check: %v", err)
	}
	if err := v.EnsureOwnedBy("u2"); !errors.Is(err, ErrForbidden) {
		t.Errorf("other user: %v", err)
	}
	if err := v.EnsureDownloadable(); !errors.Is(err, ErrVideoNotReady) {
		t.Errorf("pending download: %v", err)
	}
}
