package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/domain"
	"fiapx/video-service/internal/testdoubles"
)

type world struct {
	ctx       context.Context
	owner     domain.Owner
	repo      *testdoubles.VideoRepository
	storage   *testdoubles.ObjectStorage
	publisher *testdoubles.EventPublisher
	upload    *application.UploadVideo
	list      *application.ListVideos
	update    *application.UpdateVideoStatus
	download  *application.DownloadZip
	relay     *application.OutboxRelay
	videos    map[string]string
	lastErr   error
}

func newWorld() *world {
	repo := testdoubles.NewVideoRepository()
	storage := testdoubles.NewObjectStorage()
	cache := testdoubles.NewVideoListCache()
	publisher := &testdoubles.EventPublisher{}
	clock := testdoubles.FixedClock{At: time.Now()}
	return &world{
		ctx:       context.Background(),
		repo:      repo,
		storage:   storage,
		publisher: publisher,
		upload:    application.NewUploadVideo(repo, storage, cache, &testdoubles.SequentialIDs{}, clock),
		list:      application.NewListVideos(repo, cache),
		update:    application.NewUpdateVideoStatus(repo, cache, clock),
		download:  application.NewDownloadZip(repo, storage),
		relay:     application.NewOutboxRelay(repo, publisher, 100, time.Second),
		videos:    map[string]string{},
	}
}

func (w *world) authenticatedAs(user string) error {
	w.owner = domain.Owner{ID: user, Email: user + "@fiapx.local"}
	return nil
}

func (w *world) sendVideo(name string) error {
	video, err := w.upload.Execute(w.ctx, application.UploadVideoInput{
		Owner: w.owner, OriginalName: name, Content: strings.NewReader("bytes"), Size: 5,
	})
	w.lastErr = err
	if err == nil {
		w.videos[name] = video.ID
	}
	return nil
}

func (w *world) sendVideos(list string) error {
	for _, name := range strings.Split(list, ",") {
		if err := w.sendVideo(strings.TrimSpace(name)); err != nil {
			return err
		}
	}
	return w.lastErr
}

func (w *world) video(name string) (*domain.Video, error) {
	return w.repo.FindByID(w.ctx, w.videos[name])
}

func (w *world) statusShouldBe(name, status string) error {
	v, err := w.video(name)
	if err != nil {
		return err
	}
	if string(v.Status) != status {
		return fmt.Errorf("status = %s, want %s", v.Status, status)
	}
	return nil
}

func (w *world) publishedCount(routingKey string) (int, error) {
	if _, err := w.relay.PublishPending(w.ctx); err != nil {
		return 0, err
	}
	count := 0
	for _, m := range w.publisher.Messages {
		if m.RoutingKey == routingKey {
			count++
		}
	}
	return count, nil
}

func (w *world) eventsPublished(expected int, routingKey string) error {
	count, err := w.publishedCount(routingKey)
	if err != nil {
		return err
	}
	if count != expected {
		return fmt.Errorf("%d %s events published, want %d", count, routingKey, expected)
	}
	return nil
}

func (w *world) eventPublished(routingKey string) error {
	return w.eventsPublished(1, routingKey)
}

func (w *world) emit(routingKey string, event application.VideoStatusChanged) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return w.update.Handle(w.ctx, routingKey, body)
}

func (w *world) processingStarted(name string) error {
	return w.emit(application.RoutingVideoProcessing, application.VideoStatusChanged{VideoID: w.videos[name]})
}

func (w *world) processingCompleted(name string, frames int) error {
	zipKey := "zips/" + w.videos[name] + ".zip"
	w.storage.Objects[zipKey] = []byte("PK")
	return w.emit(application.RoutingVideoProcessed, application.VideoStatusChanged{VideoID: w.videos[name], ZipKey: zipKey, FrameCount: frames})
}

func (w *world) processingFailed(name, reason string) error {
	return w.emit(application.RoutingVideoFailed, application.VideoStatusChanged{VideoID: w.videos[name], Reason: reason})
}

func (w *world) canDownload(fileName string) error {
	for _, id := range w.videos {
		download, err := w.download.Execute(w.ctx, w.owner.ID, id)
		if err == nil && download.FileName == fileName {
			return download.Content.Close()
		}
	}
	return fmt.Errorf("download %s not available", fileName)
}

func (w *world) failureReasonShouldBe(reason string) error {
	for name := range w.videos {
		v, _ := w.video(name)
		if v.FailureReason == reason {
			return nil
		}
	}
	return fmt.Errorf("no video failed with reason %q", reason)
}

func (w *world) downloadRefused(name string) error {
	if _, err := w.download.Execute(w.ctx, w.owner.ID, w.videos[name]); !errors.Is(err, domain.ErrVideoNotReady) {
		return fmt.Errorf("expected download refusal, got %v", err)
	}
	return nil
}

func (w *world) listingHas(expected int) error {
	videos, err := w.list.Execute(w.ctx, w.owner.ID)
	if err != nil {
		return err
	}
	if len(videos) != expected {
		return fmt.Errorf("listing has %d videos, want %d", len(videos), expected)
	}
	return nil
}

func (w *world) rejectedAsInvalidFormat() error {
	if !errors.Is(w.lastErr, domain.ErrUnsupportedFormat) {
		return fmt.Errorf("expected unsupported format, got %v", w.lastErr)
	}
	return nil
}

func initializeScenario(sc *godog.ScenarioContext) {
	w := newWorld()
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = *newWorld()
		return ctx, nil
	})

	sc.Step(`^que estou autenticado como "([^"]*)"$`, w.authenticatedAs)
	sc.Step(`^eu envio o vídeo "([^"]*)"$`, w.sendVideo)
	sc.Step(`^eu envio os vídeos "([^"]*)"$`, w.sendVideos)
	sc.Step(`^o vídeo "([^"]*)" deve estar com status "([^"]*)"$`, w.statusShouldBe)
	sc.Step(`^um evento "([^"]*)" deve ser publicado$`, w.eventPublished)
	sc.Step(`^(\d+) eventos "([^"]*)" devem ser publicados$`, w.eventsPublished)
	sc.Step(`^o processador informa que o vídeo "([^"]*)" começou a ser processado$`, w.processingStarted)
	sc.Step(`^o processador conclui o vídeo "([^"]*)" com (\d+) frames$`, w.processingCompleted)
	sc.Step(`^o processador informa falha no vídeo "([^"]*)" com o motivo "([^"]*)"$`, w.processingFailed)
	sc.Step(`^eu consigo baixar o arquivo "([^"]*)"$`, w.canDownload)
	sc.Step(`^o motivo da falha deve ser "([^"]*)"$`, w.failureReasonShouldBe)
	sc.Step(`^o download do vídeo "([^"]*)" deve ser recusado$`, w.downloadRefused)
	sc.Step(`^devo ter (\d+) vídeos na minha listagem$`, w.listingHas)
	sc.Step(`^o envio deve ser recusado por formato inválido$`, w.rejectedAsInvalidFormat)
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: initializeScenario,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"."},
			Strict:   true,
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("BDD scenarios failed")
	}
}
