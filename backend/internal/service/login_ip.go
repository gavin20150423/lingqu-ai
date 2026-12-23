package service

import (
	"context"
	"errors"
	"time"
)

const (
	LoginIPThreshold     = 10
	LoginIPWindowMinutes = 10
	LoginIPBlocked       = "blocked"
	LoginIPAllowed       = "allowed"
	LoginIPReleased      = "released"
)

var ErrLoginIPConflict = errors.New("login IP rule changed or action not applicable")

type LoginIPEntry struct {
	IP         string     `json:"ip"`
	Status     string     `json:"status"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason"`
	Failures   int        `json:"failures"`
	BlockedAt  *time.Time `json:"blocked_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	OperatorID *int64     `json:"operator_id"`
	Note       string     `json:"note"`
}

type LoginIPChange struct {
	IP     string `json:"ip"`
	Action string `json:"action"`
	Note   string `json:"note"`
}

type LoginIPPage struct {
	Items         []LoginIPEntry   `json:"items"`
	Page          int              `json:"page"`
	PageSize      int              `json:"page_size"`
	Total         int64            `json:"total"`
	Counts        map[string]int64 `json:"counts"`
	Threshold     int              `json:"threshold"`
	WindowMinutes int              `json:"window_minutes"`
	ClientIP      string           `json:"client_ip"`
	AutoProtected bool             `json:"auto_protected"`
}

type LoginIPRepository interface {
	Status(ctx context.Context, ip string) (string, error)
	RecordFailure(ctx context.Context, ip string) (bool, error)
	Change(ctx context.Context, change LoginIPChange, operator int64) (LoginIPEntry, error)
	List(ctx context.Context, status, search string, page, size int) (LoginIPPage, error)
}
