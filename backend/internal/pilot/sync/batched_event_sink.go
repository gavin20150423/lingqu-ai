package sync

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

const (
	eventSinkQueueSize = 65536
	eventSinkBatchSize = 256
	eventSinkFlushWait = 5 * time.Millisecond
)

// BatchedEventSink keeps report handlers independent from PostgreSQL latency.
// A bounded queue protects request traffic; one worker combines events into
// multi-row inserts to reduce DB round trips under high concurrency.
type BatchedEventSink struct {
	db      *sql.DB
	queue   chan httpapi.DispatchEvent
	dropped atomic.Uint64
	stopped chan struct{}
}

func NewBatchedEventSink(ctx context.Context, db *sql.DB) *BatchedEventSink {
	sink := &BatchedEventSink{
		db:      db,
		queue:   make(chan httpapi.DispatchEvent, eventSinkQueueSize),
		stopped: make(chan struct{}),
	}
	go sink.run(ctx)
	return sink
}

func (s *BatchedEventSink) Publish(_ context.Context, event httpapi.DispatchEvent) error {
	if s == nil || s.db == nil {
		return nil
	}
	select {
	case s.queue <- event:
	default:
		dropped := s.dropped.Add(1)
		if dropped == 1 || dropped%1000 == 0 {
			log.Printf("subpilot event queue full: dropped=%d", dropped)
		}
	}
	return nil
}

// Wait for the final flush after the owner has stopped publishers and cancelled
// the sink context. Closing the DB before this point would lose queued reports.
func (s *BatchedEventSink) Wait() { <-s.stopped }

func (s *BatchedEventSink) run(ctx context.Context) {
	defer close(s.stopped)
	timer := time.NewTimer(eventSinkFlushWait)
	defer timer.Stop()
	batch := make([]httpapi.DispatchEvent, 0, eventSinkBatchSize)
	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case event := <-s.queue:
					batch = append(batch, event)
					if len(batch) == cap(batch) {
						s.flush(batch)
						batch = batch[:0]
					}
				default:
					s.flush(batch)
					return
				}
			}
		case event := <-s.queue:
			batch = append(batch, event)
			if len(batch) == cap(batch) {
				s.flush(batch)
				batch = batch[:0]
				resetEventSinkTimer(timer)
			}
		case <-timer.C:
			s.flush(batch)
			batch = batch[:0]
			timer.Reset(eventSinkFlushWait)
		}
	}
}

func resetEventSinkTimer(timer *time.Timer) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(eventSinkFlushWait)
}

func (s *BatchedEventSink) flush(batch []httpapi.DispatchEvent) {
	if len(batch) == 0 || s == nil || s.db == nil {
		return
	}
	var query strings.Builder
	_, _ = query.WriteString(`INSERT INTO subpilot_events (
request_id, group_id, api_key_id, account_id, event_type, status_code, error_type,
duration_ms, first_token_ms, official_usd_used, request_type, stream, created_at
) VALUES `)
	args := make([]any, 0, len(batch)*13)
	for index, event := range batch {
		if index > 0 {
			_ = query.WriteByte(',')
		}
		base := index*13 + 1
		// Explicitly type the amount so NULLIF's integer zero cannot force an int4 bind.
		fmt.Fprintf(&query,
			"($%d,$%d,NULLIF($%d,''),NULLIF($%d,''),$%d,NULLIF($%d,0),NULLIF($%d,''),NULLIF($%d,0),NULLIF($%d,0),NULLIF($%d::numeric,0),$%d,$%d,$%d)",
			base, base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9, base+10, base+11, base+12,
		)
		occurredAt := event.OccurredAt
		if occurredAt.IsZero() {
			occurredAt = time.Now()
		}
		args = append(args,
			event.RequestID,
			event.GroupID,
			event.APIKeyID,
			event.AccountID,
			string(event.Type),
			event.StatusCode,
			string(event.ErrorType),
			event.LatencyMS,
			event.FirstTokenMS,
			event.OfficialUSDUsed,
			event.RequestType,
			event.Stream,
			occurredAt,
		)
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(flushCtx, query.String(), args...); err != nil {
		log.Printf("flush subpilot event batch: size=%d error=%v", len(batch), err)
	}
}
