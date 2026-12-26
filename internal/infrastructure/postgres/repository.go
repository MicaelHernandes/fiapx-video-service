package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"fiapx/video-service/internal/application"
	"fiapx/video-service/internal/domain"
)

//go:embed migrations/*.sql
var migrations embed.FS

const videoColumns = `id, user_id, user_email, original_name, object_key, zip_key, frame_count, status, failure_reason, created_at, updated_at`

type Repository struct {
	pool *pgxpool.Pool
}

func Connect(ctx context.Context, url string) (*Repository, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Repository{pool: pool}, nil
}

func (r *Repository) Close() { r.pool.Close() }

func (r *Repository) Migrate(ctx context.Context) error {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		script, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		if _, err := r.pool.Exec(ctx, string(script)); err != nil {
			return fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func (r *Repository) CreateWithEvent(ctx context.Context, v *domain.Video, event application.OutboxEvent) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO videos (`+videoColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			v.ID, v.Owner.ID, v.Owner.Email, v.OriginalName, v.ObjectKey, v.ZipKey, v.FrameCount,
			v.Status, v.FailureReason, v.CreatedAt, v.UpdatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO outbox (id, routing_key, payload, created_at) VALUES ($1,$2,$3,$4)`,
			event.ID, event.RoutingKey, event.Payload, event.CreatedAt)
		return err
	})
}

func (r *Repository) FindByID(ctx context.Context, id string) (*domain.Video, error) {
	row := r.pool.QueryRow(ctx, `SELECT `+videoColumns+` FROM videos WHERE id::text = $1`, id)
	v, err := scanVideo(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrVideoNotFound
	}
	return v, err
}

func (r *Repository) ListByOwner(ctx context.Context, ownerID string) ([]domain.Video, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+videoColumns+` FROM videos WHERE user_id = $1 ORDER BY created_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	videos := []domain.Video{}
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		videos = append(videos, *v)
	}
	return videos, rows.Err()
}

func (r *Repository) Update(ctx context.Context, v *domain.Video) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE videos SET status = $2, zip_key = $3, frame_count = $4, failure_reason = $5, updated_at = $6 WHERE id = $1`,
		v.ID, v.Status, v.ZipKey, v.FrameCount, v.FailureReason, v.UpdatedAt)
	return err
}

func (r *Repository) ProcessPending(ctx context.Context, limit int, handle func(application.OutboxEvent) error) (int, error) {
	processed := 0
	var publishErr error
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, routing_key, payload, created_at FROM outbox
			WHERE published_at IS NULL ORDER BY created_at LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
		if err != nil {
			return err
		}
		events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (application.OutboxEvent, error) {
			var e application.OutboxEvent
			err := row.Scan(&e.ID, &e.RoutingKey, &e.Payload, &e.CreatedAt)
			return e, err
		})
		if err != nil {
			return err
		}

		for _, event := range events {
			if publishErr = handle(event); publishErr != nil {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = $1`, event.ID); err != nil {
				return err
			}
			processed++
		}
		return nil
	})
	return processed, errors.Join(err, publishErr)
}

func scanVideo(row pgx.Row) (*domain.Video, error) {
	var v domain.Video
	err := row.Scan(&v.ID, &v.Owner.ID, &v.Owner.Email, &v.OriginalName, &v.ObjectKey, &v.ZipKey,
		&v.FrameCount, &v.Status, &v.FailureReason, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
