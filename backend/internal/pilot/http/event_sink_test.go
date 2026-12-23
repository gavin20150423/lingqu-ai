package httpapi

import (
	"context"
	"testing"
)

func TestBufferedEventSinkStoresRecentEventsWithoutBlocking(t *testing.T) {
	sink := NewBufferedEventSink(2)

	if err := sink.Publish(context.Background(), DispatchEvent{RequestID: "req_1"}); err != nil {
		t.Fatalf("publish req_1: %v", err)
	}
	if err := sink.Publish(context.Background(), DispatchEvent{RequestID: "req_2"}); err != nil {
		t.Fatalf("publish req_2: %v", err)
	}
	if err := sink.Publish(context.Background(), DispatchEvent{RequestID: "req_3"}); err != nil {
		t.Fatalf("publish req_3: %v", err)
	}

	events := sink.Events()
	if len(events) != 2 {
		t.Fatalf("events length = %d, want 2", len(events))
	}
	if events[0].RequestID != "req_2" || events[1].RequestID != "req_3" {
		t.Fatalf("events = %+v", events)
	}
}
