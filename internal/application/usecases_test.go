package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/domain"
	"fiapx/video-service/internal/testdoubles"
)

var (
	ctx   = context.Background()
	clock = testdoubles.FixedClock{At: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}
	owner = domain.Owner{ID: "u1", Email: "u1@fiapx.local"}
)

type fixture struct {
	repo    *testdoubles.VideoRepository
	storage *testdoubles.ObjectStorage
	cache   *testdoubles.VideoListCache
	ids     *testdoubles.SequentialIDs
}

func newFixture() fixture {
	return fixture{
		repo:    testdoubles.NewVideoRepository(),
		storage: testdoubles.NewObjectStorage(),
		cache:   testdoubles.NewVideoListCache(),
		ids:     &testdoubles.SequentialIDs{},
	}
}

func (f fixture) upload(t *testing.T, name string) *domain.Video {
	t.Helper()
	uc := application.NewUploadVideo(f.repo, f.storage, f.cache, f.ids, clock)
	v, err := uc.Execute(ctx, application.UploadVideoInput{
		Owner: owner, OriginalName: name, ContentType: "video/mp4", Size: 4, Content: strings.NewReader("data"),
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	return v
}

func TestUploadStoresVideoAndQueuesEvent(t *testing.T) {
	f := newFixture()

	v := f.upload(t, "clip.mp4")

	if string(f.storage.Objects[v.ObjectKey]) != "data" {
		t.Error("video content not stored")
	}
	if len(f.repo.Outbox) != 1 || f.repo.Outbox[0].RoutingKey != application.RoutingVideoUploaded {
		t.Fatalf("outbox = %+v", f.repo.Outbox)
	}
	var event application.VideoUploaded
	if err := json.Unmarshal(f.repo.Outbox[0].Payload, &event); err != nil {
		t.Fatal(err)
	}
	if event.VideoID != v.ID || event.UserEmail != owner.Email || event.ObjectKey != v.ObjectKey {
		t.Errorf("event = %+v", event)
	}
	if len(f.cache.Invalidated) != 1 {
		t.Error("cache should be invalidated")
	}
}

func TestUploadRejectsUnsupportedFormat(t *testing.T) {
	f := newFixture()
	uc := application.NewUploadVideo(f.repo, f.storage, f.cache, f.ids, clock)

	_, err := uc.Execute(ctx, application.UploadVideoInput{Owner: owner, OriginalName: "doc.pdf", Content: strings.NewReader("")})

	if !errors.Is(err, domain.ErrUnsupportedFormat) {
		t.Errorf("err = %v", err)
	}
	if len(f.storage.Objects) != 0 {
		t.Error("nothing should be stored")
	}
}

func TestUploadFailsWhenStorageFails(t *testing.T) {
	f := newFixture()
	f.storage.FailWith = testdoubles.ErrBoom
	uc := application.NewUploadVideo(f.repo, f.storage, f.cache, f.ids, clock)

	_, err := uc.Execute(ctx, application.UploadVideoInput{Owner: owner, OriginalName: "a.mp4", Content: strings.NewReader("x")})

	if !errors.Is(err, testdoubles.ErrBoom) || len(f.repo.Videos) != 0 {
		t.Errorf("err = %v, videos = %d", err, len(f.repo.Videos))
	}
}

func TestUploadCompensatesStorageWhenPersistenceFails(t *testing.T) {
	f := newFixture()
	f.repo.FailWith = testdoubles.ErrBoom
	uc := application.NewUploadVideo(f.repo, f.storage, f.cache, f.ids, clock)

	_, err := uc.Execute(ctx, application.UploadVideoInput{Owner: owner, OriginalName: "a.mp4", Content: strings.NewReader("x")})

	if !errors.Is(err, testdoubles.ErrBoom) {
		t.Errorf("err = %v", err)
	}
	if len(f.storage.Objects) != 0 {
		t.Error("stored object should be removed")
	}
}

func TestListUsesCacheAfterFirstLoad(t *testing.T) {
	f := newFixture()
	f.upload(t, "a.mp4")
	uc := application.NewListVideos(f.repo, f.cache)

	first, err := uc.Execute(ctx, owner.ID)
	if err != nil || len(first) != 1 {
		t.Fatalf("first = %v, err = %v", first, err)
	}

	f.repo.FailWith = testdoubles.ErrBoom
	second, err := uc.Execute(ctx, owner.ID)
	if err != nil || len(second) != 1 {
		t.Errorf("cached list expected, got %v, err = %v", second, err)
	}
}

func TestListPropagatesRepositoryError(t *testing.T) {
	f := newFixture()
	f.repo.FailWith = testdoubles.ErrBoom

	if _, err := application.NewListVideos(f.repo, f.cache).Execute(ctx, owner.ID); !errors.Is(err, testdoubles.ErrBoom) {
		t.Errorf("err = %v", err)
	}
}

func statusEvent(t *testing.T, e application.VideoStatusChanged) []byte {
	t.Helper()
	body, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestUpdateStatusFullLifecycle(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "a.mp4")
	uc := application.NewUpdateVideoStatus(f.repo, f.cache, clock)

	steps := []struct {
		key  string
		want domain.Status
	}{
		{application.RoutingVideoProcessing, domain.StatusProcessing},
		{application.RoutingVideoProcessed, domain.StatusDone},
	}
	for _, s := range steps {
		body := statusEvent(t, application.VideoStatusChanged{VideoID: v.ID, ZipKey: "zips/a.zip", FrameCount: 3})
		if err := uc.Handle(ctx, s.key, body); err != nil {
			t.Fatalf("%s: %v", s.key, err)
		}
		if got := f.repo.Videos[v.ID].Status; got != s.want {
			t.Errorf("after %s status = %s, want %s", s.key, got, s.want)
		}
	}
}

func TestUpdateStatusFailureStoresReason(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "a.mp4")
	uc := application.NewUpdateVideoStatus(f.repo, f.cache, clock)

	if err := uc.Handle(ctx, application.RoutingVideoFailed, statusEvent(t, application.VideoStatusChanged{VideoID: v.ID, Reason: "corrupted"})); err != nil {
		t.Fatal(err)
	}

	got := f.repo.Videos[v.ID]
	if got.Status != domain.StatusFailed || got.FailureReason != "corrupted" {
		t.Errorf("video = %+v", got)
	}
}

func TestUpdateStatusIgnoresOutOfOrderEvents(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "a.mp4")
	uc := application.NewUpdateVideoStatus(f.repo, f.cache, clock)
	_ = uc.Handle(ctx, application.RoutingVideoProcessed, statusEvent(t, application.VideoStatusChanged{VideoID: v.ID, ZipKey: "z"}))

	err := uc.Handle(ctx, application.RoutingVideoProcessing, statusEvent(t, application.VideoStatusChanged{VideoID: v.ID}))

	if err != nil || f.repo.Videos[v.ID].Status != domain.StatusDone {
		t.Errorf("err = %v, status = %s", err, f.repo.Videos[v.ID].Status)
	}
}

func TestUpdateStatusErrors(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "a.mp4")
	uc := application.NewUpdateVideoStatus(f.repo, f.cache, clock)

	if err := uc.Handle(ctx, application.RoutingVideoFailed, []byte("{")); err == nil {
		t.Error("invalid json should fail")
	}
	if err := uc.Handle(ctx, application.RoutingVideoFailed, statusEvent(t, application.VideoStatusChanged{VideoID: "missing"})); !errors.Is(err, domain.ErrVideoNotFound) {
		t.Errorf("missing video err = %v", err)
	}
	if err := uc.Handle(ctx, "video.unknown", statusEvent(t, application.VideoStatusChanged{VideoID: v.ID})); err == nil {
		t.Error("unknown routing key should fail")
	}
	f.repo.FailWith = testdoubles.ErrBoom
	if err := uc.Handle(ctx, application.RoutingVideoFailed, statusEvent(t, application.VideoStatusChanged{VideoID: v.ID})); !errors.Is(err, testdoubles.ErrBoom) {
		t.Errorf("update err = %v", err)
	}
}

func TestDownloadZip(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "holiday.mp4")
	uc := application.NewDownloadZip(f.repo, f.storage)

	if _, err := uc.Execute(ctx, owner.ID, v.ID); !errors.Is(err, domain.ErrVideoNotReady) {
		t.Errorf("pending download err = %v", err)
	}

	done := f.repo.Videos[v.ID]
	_ = done.Complete("zips/holiday.zip", 2, clock.Now())
	f.repo.Videos[v.ID] = done
	f.storage.Objects["zips/holiday.zip"] = []byte("zip")

	download, err := uc.Execute(ctx, owner.ID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = download.Content.Close() }()
	body, _ := io.ReadAll(download.Content)
	if download.FileName != "holiday_frames.zip" || string(body) != "zip" {
		t.Errorf("download = %s %q", download.FileName, body)
	}
}

func TestDownloadZipHidesOtherUsersVideos(t *testing.T) {
	f := newFixture()
	v := f.upload(t, "a.mp4")
	uc := application.NewDownloadZip(f.repo, f.storage)

	if _, err := uc.Execute(ctx, "intruder", v.ID); !errors.Is(err, domain.ErrVideoNotFound) {
		t.Errorf("err = %v", err)
	}
	if _, err := uc.Execute(ctx, owner.ID, "missing"); !errors.Is(err, domain.ErrVideoNotFound) {
		t.Errorf("missing err = %v", err)
	}
}

func TestOutboxRelayPublishesPendingOnce(t *testing.T) {
	f := newFixture()
	f.upload(t, "a.mp4")
	f.upload(t, "b.mp4")
	publisher := &testdoubles.EventPublisher{}
	relay := application.NewOutboxRelay(f.repo, publisher, 10, time.Millisecond)

	n, err := relay.PublishPending(ctx)
	if err != nil || n != 2 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	n, _ = relay.PublishPending(ctx)
	if n != 0 || len(publisher.Messages) != 2 {
		t.Errorf("second run n = %d, messages = %d", n, len(publisher.Messages))
	}
}

func TestOutboxRelayKeepsEventsWhenBrokerFails(t *testing.T) {
	f := newFixture()
	f.upload(t, "a.mp4")
	publisher := &testdoubles.EventPublisher{FailWith: testdoubles.ErrBoom}
	relay := application.NewOutboxRelay(f.repo, publisher, 10, time.Millisecond)

	if _, err := relay.PublishPending(ctx); !errors.Is(err, testdoubles.ErrBoom) {
		t.Errorf("err = %v", err)
	}

	publisher.FailWith = nil
	if n, _ := relay.PublishPending(ctx); n != 1 {
		t.Errorf("event should be retried, n = %d", n)
	}
}

func TestOutboxRelayRunStopsOnCancel(t *testing.T) {
	f := newFixture()
	f.upload(t, "a.mp4")
	publisher := &testdoubles.EventPublisher{}
	relay := application.NewOutboxRelay(f.repo, publisher, 10, time.Millisecond)
	runCtx, cancel := context.WithCancel(ctx)

	done := make(chan struct{})
	go func() { relay.Run(runCtx); close(done) }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	<-done

	if len(publisher.Messages) != 1 {
		t.Errorf("messages = %d", len(publisher.Messages))
	}
}
