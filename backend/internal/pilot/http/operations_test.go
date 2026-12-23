package httpapi

import (
	"context"
	"io"
	"log"
	"testing"
	"time"
)

func TestAlertBackgroundTaskFailureSuppressesSynchronizationTasks(t *testing.T) {
	for _, task := range []string{"balance_sync", "cost_sync", "probe_sync"} {
		t.Run(task, func(t *testing.T) {
			notifier := &recordingNotifier{}
			alertBackgroundTaskFailure(
				context.Background(),
				&recordingAdminStore{},
				notifier,
				task,
				"upstream unavailable",
				time.Now(),
				log.New(io.Discard, "", 0),
			)
			if len(notifier.messages) != 0 {
				t.Fatalf("synchronization task %q sent a notification: %+v", task, notifier.messages)
			}
		})
	}
}

func TestAlertBackgroundTaskFailureStillNotifiesNonSynchronizationTask(t *testing.T) {
	notifier := &recordingNotifier{}
	alertBackgroundTaskFailure(
		context.Background(),
		&recordingAdminStore{},
		notifier,
		"snapshot_loader",
		"database unavailable",
		time.Now(),
		log.New(io.Discard, "", 0),
	)
	if len(notifier.messages) != 1 {
		t.Fatalf("non-synchronization task notifications = %+v, want exactly one", notifier.messages)
	}
}
