package storage

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestApplyPostgresPoolConfigBoundsConnections(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	applyPostgresPoolConfig(db, PostgresPoolConfig{
		MaxOpenConns: 16, MaxIdleConns: 8,
		ConnMaxLifetime: 30 * time.Minute, ConnMaxIdleTime: 5 * time.Minute,
	})

	if got := db.Stats().MaxOpenConnections; got != 16 {
		t.Fatalf("max open connections = %d, want 16", got)
	}
}
