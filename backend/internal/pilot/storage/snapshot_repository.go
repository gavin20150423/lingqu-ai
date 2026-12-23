package storage

import (
	"context"
	"database/sql"
	"time"
)

type SnapshotRepository struct {
	db *sql.DB
}

type RuntimeSnapshot struct {
	GroupID   string
	Payload   string
	CreatedAt time.Time
}

func NewSnapshotRepository(db *sql.DB) *SnapshotRepository {
	return &SnapshotRepository{db: db}
}

func (r *SnapshotRepository) SaveRuntimeSnapshot(ctx context.Context, snapshot RuntimeSnapshot) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO subpilot_runtime_snapshots (group_id, payload, created_at)
VALUES ($1, $2::jsonb, $3)`,
		snapshot.GroupID,
		snapshot.Payload,
		snapshot.CreatedAt,
	)
	return err
}
