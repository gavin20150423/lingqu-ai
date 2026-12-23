package httpapi

import (
	"context"
	"sync"
)

type BufferedEventSink struct {
	mu       sync.Mutex
	capacity int
	events   []DispatchEvent
}

func NewBufferedEventSink(capacity int) *BufferedEventSink {
	if capacity <= 0 {
		capacity = 1024
	}
	return &BufferedEventSink{capacity: capacity}
}

func (s *BufferedEventSink) Publish(_ context.Context, event DispatchEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == s.capacity {
		copy(s.events, s.events[1:])
		s.events[len(s.events)-1] = event
		return nil
	}
	s.events = append(s.events, event)
	return nil
}

func (s *BufferedEventSink) Events() []DispatchEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := make([]DispatchEvent, len(s.events))
	copy(events, s.events)
	return events
}
