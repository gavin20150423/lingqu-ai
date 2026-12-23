package service

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestChannelQualityPreviewScope(t *testing.T) {
	q, _ := qualityFixture()
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	q.db = db
	id := "9ab5f004-fac4-4abc-b55c-1ff374612041"
	ctx := context.Background()
	_, err = q.Preview(ctx, 3, "visible", id, []int64{4}, true)
	require.ErrorIs(t, err, ErrQualityPreview)
	_, err = q.Frames(ctx, 3, "visible", id, []int64{4}, true)
	require.ErrorIs(t, err, ErrQualityPreview)
	m.ExpectQuery("SELECT g.platform, COALESCE.*p.published").WithArgs(3, "visible", "frames:"+id, true).WillReturnRows(
		sqlmock.NewRows([]string{"platform", "png"}).AddRow("openai", "reviewed"))
	frames, err := q.Frames(ctx, 3, "visible", id, []int64{3}, true)
	require.NoError(t, err)
	require.Equal(t, "reviewed", frames)
	for _, c := range []struct {
		model      string
		public, ok bool
	}{{"visible", true, true}, {"private", true, false}, {"private", false, true}} {
		m.ExpectQuery("SELECT g.platform, COALESCE.*p.published").WithArgs(3, c.model, id, c.public).WillReturnRows(
			sqlmock.NewRows([]string{"platform", "svg"}).AddRow("openai", "<svg/>"))
		image, err := q.Preview(ctx, 3, c.model, id, []int64{3}, c.public)
		if c.ok {
			require.NoError(t, err)
			require.Equal(t, "<svg/>", image)
		} else {
			require.ErrorIs(t, err, ErrQualityPreview)
			require.Empty(t, image)
		}
	}
	require.NoError(t, m.ExpectationsWereMet())
}

func TestChannelQualityEnrollment(t *testing.T) {
	q, job := qualityFixture()
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	q.db = db
	ctx := context.Background()
	for _, c := range []struct{ selectGroup, confirm, ok bool }{{true, false, false}, {true, true, true}, {false, false, true}} {
		m.ExpectBegin()
		m.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs(5).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectQuery("SELECT bool_or").WithArgs(5, 3).WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
		if c.ok {
			m.ExpectExec("UPDATE channel_quality_plans SET participating=.*queued_at=NULL.*next_run_at=").WithArgs(5, 3, c.selectGroup).WillReturnResult(sqlmock.NewResult(0, 2))
			m.ExpectCommit()
		} else {
			m.ExpectRollback()
		}
		err = q.SetParticipation(ctx, 5, 3, c.selectGroup, c.confirm)
		if c.ok {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrQualityCost)
		}
	}
	m.ExpectExec("UPDATE channel_quality_plans SET queued_at=now.*AND participating").WithArgs(8, 5).WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("SELECT participating").WithArgs(8, 5).WillReturnRows(sqlmock.NewRows([]string{"participating"}).AddRow(false))
	require.ErrorIs(t, q.Queue(ctx, 5, 8, true), ErrQualityExcluded)
	job.generation = 9
	m.ExpectQuery("SELECT participating").WithArgs(8, 9, 5, 3).WillReturnRows(sqlmock.NewRows([]string{"participating"}).AddRow(false))
	_, reason := q.probe(ctx, job)
	require.Equal(t, ErrQualityExcluded.Error(), reason)
	require.NoError(t, m.ExpectationsWereMet())
}

func TestChannelQualityRetainTwelve(t *testing.T) {
	var history []QualitySample
	var scores []int
	for i := 1; i <= 14; i++ {
		if i == 14 {
			history, scores = recordQuality(history, scores, QualitySample{Status: "invalid"})
			continue
		}
		score := i
		history, scores = recordQuality(history, scores, QualitySample{Score: &score})
	}
	require.Len(t, history, 12)
	require.Nil(t, history[0].Score)
	require.Equal(t, 13, *history[1].Score)
	require.Equal(t, 3, *history[11].Score)
}
