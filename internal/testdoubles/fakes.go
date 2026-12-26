package testdoubles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/domain"
)

type VideoRepository struct {
	mu        sync.Mutex
	Videos    map[string]domain.Video
	Outbox    []application.OutboxEvent
	Published map[string]bool
	FailWith  error
}

func NewVideoRepository() *VideoRepository {
	return &VideoRepository{Videos: map[string]domain.Video{}, Published: map[string]bool{}}
}

func (r *VideoRepository) CreateWithEvent(_ context.Context, v *domain.Video, e application.OutboxEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.FailWith != nil {
		return r.FailWith
	}
	r.Videos[v.ID] = *v
	r.Outbox = append(r.Outbox, e)
	return nil
}

func (r *VideoRepository) FindByID(_ context.Context, id string) (*domain.Video, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.Videos[id]
	if !ok {
		return nil, domain.ErrVideoNotFound
	}
	return &v, nil
}

func (r *VideoRepository) ListByOwner(_ context.Context, ownerID string) ([]domain.Video, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.FailWith != nil {
		return nil, r.FailWith
	}
	var result []domain.Video
	for _, v := range r.Videos {
		if v.Owner.ID == ownerID {
			result = append(result, v)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (r *VideoRepository) Update(_ context.Context, v *domain.Video) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.FailWith != nil {
		return r.FailWith
	}
	r.Videos[v.ID] = *v
	return nil
}

func (r *VideoRepository) ProcessPending(_ context.Context, limit int, handle func(application.OutboxEvent) error) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	processed := 0
	for _, e := range r.Outbox {
		if processed == limit {
			break
		}
		if r.Published[e.ID] {
			continue
		}
		if err := handle(e); err != nil {
			return processed, err
		}
		r.Published[e.ID] = true
		processed++
	}
	return processed, nil
}

type ObjectStorage struct {
	mu       sync.Mutex
	Objects  map[string][]byte
	FailWith error
}

func NewObjectStorage() *ObjectStorage {
	return &ObjectStorage{Objects: map[string][]byte{}}
}

func (s *ObjectStorage) Put(_ context.Context, key string, content io.Reader, _ int64, _ string) error {
	if s.FailWith != nil {
		return s.FailWith
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Objects[key] = data
	return nil
}

func (s *ObjectStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.Objects[key]
	if !ok {
		return nil, fmt.Errorf("object %s not found", key)
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *ObjectStorage) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Objects, key)
	return nil
}

type VideoListCache struct {
	mu          sync.Mutex
	Entries     map[string][]domain.Video
	Invalidated []string
}

func NewVideoListCache() *VideoListCache {
	return &VideoListCache{Entries: map[string][]domain.Video{}}
}

func (c *VideoListCache) Get(_ context.Context, ownerID string) ([]domain.Video, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.Entries[ownerID]
	return v, ok
}

func (c *VideoListCache) Set(_ context.Context, ownerID string, videos []domain.Video) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Entries[ownerID] = videos
}

func (c *VideoListCache) Invalidate(_ context.Context, ownerID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.Entries, ownerID)
	c.Invalidated = append(c.Invalidated, ownerID)
}

type PublishedMessage struct {
	RoutingKey string
	Payload    []byte
}

type EventPublisher struct {
	mu       sync.Mutex
	Messages []PublishedMessage
	FailWith error
}

func (p *EventPublisher) Publish(_ context.Context, routingKey string, payload []byte) error {
	if p.FailWith != nil {
		return p.FailWith
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Messages = append(p.Messages, PublishedMessage{RoutingKey: routingKey, Payload: payload})
	return nil
}

type SequentialIDs struct {
	mu   sync.Mutex
	next int
}

func (s *SequentialIDs) NewID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	return fmt.Sprintf("id-%d", s.next)
}

type FixedClock struct {
	At time.Time
}

func (c FixedClock) Now() time.Time { return c.At }

var ErrBoom = errors.New("boom")
