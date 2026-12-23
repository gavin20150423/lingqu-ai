//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestGroupUpdateIfUnchanged(t *testing.T) {
	ctx := context.Background()
	// Store a wall-clock timestamp like PostgreSQL. The driver's default
	// Time.String() includes a monotonic suffix that cannot survive a read.
	db, err := sql.Open("sqlite", "file::memory:?_time_format=sqlite")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	defer db.Close()
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	defer client.Close()
	repo := &groupRepository{client: client}
	version := time.Date(2026, 8, 20, 7, 30, 10, 123456000, time.UTC)
	created, err := client.Group.Create().SetName("sample").SetUpdatedAt(version).Save(ctx)
	require.NoError(t, err)

	price := groupEntityToService(created)
	config := groupEntityToService(created)
	price.RateMultiplier = 1.3
	require.NoError(t, repo.UpdateIfUnchanged(ctx, price, version))
	require.False(t, price.UpdatedAt.Equal(version))
	config.Description = "stale"
	require.ErrorIs(t, repo.UpdateIfUnchanged(ctx, config, version), service.ErrGroupVersionConflict)
	// An ordinary group config save without an explicit client version must
	// also detect a concurrent pricing write after the server read the group.
	require.ErrorIs(t, repo.Update(ctx, config), service.ErrGroupVersionConflict)
	current, err := repo.GetByIDLite(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, price.RateMultiplier, current.RateMultiplier)
	require.Empty(t, current.Description)

	// Old clients can still save normally. A concurrent pricing write must respect that change.
	current.Description = "edited"
	require.NoError(t, repo.Update(ctx, current))
	require.ErrorIs(t, repo.UpdateIfUnchanged(ctx, price, price.UpdatedAt), service.ErrGroupVersionConflict)
}
