package httpapi

import (
	"context"
	"log"
	"strings"
	"time"
)

type backgroundTaskStatusRecorder interface {
	RecordBackgroundTaskStatus(context.Context, string, bool, string, int64) error
}

type notificationDedupStore interface {
	ClaimNotificationDedup(context.Context, string, int, int64) (bool, error)
}

func recordBackgroundTask(store AdminStore, ctx context.Context, task string, success bool, message string, now time.Time, logger *log.Logger) {
	recorder, ok := store.(backgroundTaskStatusRecorder)
	if !ok || recorder == nil {
		return
	}
	if err := recorder.RecordBackgroundTaskStatus(ctx, task, success, strings.TrimSpace(message), now.Unix()); err != nil && logger != nil {
		logger.Printf("record background task status %s: %v", task, err)
	}
}

func claimMergedAlert(ctx context.Context, store AdminStore, key string, now int64) (bool, error) {
	return claimMergedAlertWithWindow(ctx, store, key, now, 0)
}

func claimMergedAlertWithWindow(ctx context.Context, store AdminStore, key string, now int64, fallbackWindowMinutes int) (bool, error) {
	if store == nil {
		return true, nil
	}
	config, err := store.GetRuntimeConfig(ctx)
	if err != nil {
		return false, err
	}
	windowMinutes := config.AlertMergeWindowMinutes
	if windowMinutes <= 0 {
		windowMinutes = fallbackWindowMinutes
	}
	if windowMinutes <= 0 {
		return true, nil
	}
	dedup, ok := store.(notificationDedupStore)
	if !ok || dedup == nil {
		return true, nil
	}
	return dedup.ClaimNotificationDedup(ctx, key, windowMinutes, now)
}

func alertBackgroundTaskFailure(ctx context.Context, store AdminStore, notifier Notifier, task, message string, now time.Time, logger *log.Logger) {
	name := strings.TrimSpace(task)
	if store == nil || notifier == nil || strings.TrimSpace(message) == "" {
		return
	}
	// Synchronization failures are surfaced in the relevant operations pages and
	// retained in task history. They are often caused by an upstream endpoint and
	// must not wake operators through the global notification channels.
	if strings.HasSuffix(name, "_sync") {
		return
	}
	claimed, err := claimMergedAlertWithWindow(ctx, store, "background:"+name, now.Unix(), 30)
	if err != nil {
		if logger != nil {
			logger.Printf("claim background task alert %s: %v", task, err)
		}
		return
	}
	if !claimed {
		return
	}
	config, err := store.GetNotificationConfig(ctx)
	if err != nil {
		if logger != nil {
			logger.Printf("load notification config for background task %s: %v", task, err)
		}
		return
	}
	if err := notifier.Send(ctx, config, NotificationMessage{
		Title: "SubPilot background task failed",
		Body:  strings.TrimSpace(task) + " failed at " + now.Format(time.RFC3339) + ": " + strings.TrimSpace(message),
	}); err != nil && logger != nil {
		logger.Printf("send background task alert %s: %v", task, err)
	}
}
