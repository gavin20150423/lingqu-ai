//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestPilotOwnershipStandbyReacquiresAfterDisconnect(t *testing.T) {
	var attempts, closed atomic.Int32
	var slot atomic.Pointer[PilotAdmin]
	lost := make(chan struct{}, 1)
	next := make(chan *PilotAdmin, 2)
	stop := supervisePilot(&slot, time.Millisecond, func(ctx context.Context) (*PilotAdmin, error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("engine owner unavailable")
		}
		p := &PilotAdmin{local: &pilotLocal{background: true, cancel: func() { closed.Add(1) }}}
		return p, nil
	}, func(l *pilotLocal, ctx context.Context) {
		next <- slot.Load()
		select {
		case <-lost:
		case <-ctx.Done():
		}
	})
	defer stop()
	take := func() *PilotAdmin {
		t.Helper()
		select {
		case p := <-next:
			return p
		case <-time.After(time.Second):
			t.Fatal("standby did not acquire ownership")
		}
		return nil
	}
	first := take()
	require.NotNil(t, first)
	lost <- struct{}{}
	second := take()
	require.NotSame(t, first, second)
	require.Same(t, second, slot.Load())
	require.EqualValues(t, 1, closed.Load())
	stop()
	require.Nil(t, slot.Load())
	require.EqualValues(t, 2, closed.Load())
	require.EqualValues(t, 3, attempts.Load())
}

func TestPilotAdminLookupTracksCurrentOwner(t *testing.T) {
	t.Setenv("SUBPILOT_ADMIN_CONFIG", t.TempDir()+"/absent")
	require.Nil(t, activePilot.Load())
	resolve := PilotResolver()
	require.Nil(t, resolve().local)
	p := &PilotAdmin{local: &pilotLocal{background: true}}
	activePilot.Store(p)
	t.Cleanup(func() { activePilot.CompareAndSwap(p, nil) })
	require.Same(t, p, resolve())
	activePilot.CompareAndSwap(p, nil)
	require.Nil(t, resolve().local)
}

func TestPilotFirstRoutingEditKeepsCostAndMembership(t *testing.T) {
	for _, tc := range []struct {
		name     string
		affected int64
		changed  bool
	}{
		{"first save", 1, false}, {"concurrent pricing", 0, false}, {"trigger changes group", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			m.ExpectBegin()
			m.ExpectQuery("SELECT true FROM accounts").WithArgs("12").WillReturnRows(sqlmock.NewRows([]string{"live"}).AddRow(true))
			lock := func(changed bool) {
				rows := sqlmock.NewRows([]string{"group_id", "auto_managed"})
				if changed {
					rows.AddRow(18, true)
				}
				m.ExpectQuery("SELECT group_id,coalesce").WithArgs("12").WillReturnRows(rows)
			}
			lock(false)
			m.ExpectExec("INSERT INTO subpilot_channel_configs \\(account_id,manual_priority,probe_model\\) VALUES .*DO UPDATE SET updated_at=now\\(\\),manual_priority=\\$2,probe_model=\\$3 WHERE subpilot_channel_configs.cost_cny_per_official_usd IS NULL").WithArgs("12", "3", "my-model").WillReturnResult(sqlmock.NewResult(1, tc.affected))
			if tc.affected == 1 {
				lock(tc.changed)
			}
			wantErr := tc.affected == 0 || tc.changed
			if wantErr {
				m.ExpectRollback()
			} else {
				m.ExpectCommit()
			}
			err = savePilotRouting(t.Context(), db, "12", nil, map[string]any{"manual_priority": json.Number("3"), "probe_model": "my-model"})
			if wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, m.ExpectationsWereMet())
		})
	}
}

func TestPilotRoutingUpdateDoesNotOverwritePrice(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	require.Error(t, savePilotRouting(t.Context(), db, "1", nil, map[string]any{"cost_cny_per_official_usd": json.Number("0")}))
	m.ExpectBegin()
	m.ExpectExec("UPDATE subpilot_channel_configs SET updated_at=now\\(\\),max_concurrency=\\$2 WHERE account_id=\\$1 AND cost_cny_per_official_usd=\\$3").WithArgs("1", "2", "0.85").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectCommit()
	require.NoError(t, savePilotRouting(t.Context(), db, "1", json.Number("0.85"), map[string]any{"max_concurrency": json.Number("2")}))
	require.NoError(t, m.ExpectationsWereMet())
}
