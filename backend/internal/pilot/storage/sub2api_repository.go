package storage

import (
	"context"
	"database/sql"
	"errors"
)

type Sub2APIRepository struct {
	db *sql.DB
}

type Sub2APIAccount struct {
	ID              string
	GroupID         string
	Name            string
	Platform        string
	Type            string
	Status          string
	Schedulable     bool
	GroupPriority   int
	AccountPriority int
	Concurrency     int
	RateMultiplier  float64
	Credentials     string
}

type Sub2APIGroup struct {
	ID   string
	Name string
}

func NewSub2APIRepository(db *sql.DB) *Sub2APIRepository {
	return &Sub2APIRepository{db: db}
}

func (r *Sub2APIRepository) ResolveGroupForAPIKey(ctx context.Context, apiKeyID string) (Sub2APIGroup, error) {
	const query = `
SELECT g.id::text, COALESCE(g.name, '')
FROM api_keys k
JOIN groups g ON g.id = k.group_id
WHERE k.id = $1`
	var group Sub2APIGroup
	err := r.db.QueryRowContext(ctx, query, apiKeyID).Scan(&group.ID, &group.Name)
	return group, err
}

func (r *Sub2APIRepository) ResolveGroup(ctx context.Context, apiKeyID, groupID string) (Sub2APIGroup, error) {
	if groupID != "" {
		const query = `SELECT id::text, COALESCE(name, '') FROM groups WHERE id = $1`
		var group Sub2APIGroup
		err := r.db.QueryRowContext(ctx, query, groupID).Scan(&group.ID, &group.Name)
		return group, err
	}
	if apiKeyID == "" {
		return Sub2APIGroup{}, errors.New("api_key_id or group_id is required")
	}
	return r.ResolveGroupForAPIKey(ctx, apiKeyID)
}

func (r *Sub2APIRepository) ResolveGroupID(ctx context.Context, apiKeyID, groupID string) (string, error) {
	if groupID != "" {
		return groupID, nil
	}
	if apiKeyID == "" {
		return "", errors.New("api_key_id or group_id is required")
	}
	var resolved string
	err := r.db.QueryRowContext(ctx, "SELECT k.group_id::text FROM api_keys k WHERE k.id = $1", apiKeyID).Scan(&resolved)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func (r *Sub2APIRepository) ListAccountsForAPIKey(ctx context.Context, apiKeyID string) ([]Sub2APIAccount, error) {
	groupID, err := r.ResolveGroupID(ctx, apiKeyID, "")
	if err != nil {
		return nil, err
	}
	return r.ListAccountsForGroup(ctx, groupID)
}

func (r *Sub2APIRepository) ListAccountsForGroup(ctx context.Context, groupID string) ([]Sub2APIAccount, error) {
	const query = `
SELECT
	a.id::text,
	COALESCE(a.name, ''),
	COALESCE(a.platform, ''),
	COALESCE(a.type, ''),
	COALESCE(a.status, ''),
	COALESCE(a.schedulable, true),
	COALESCE(ag.priority, 0),
	COALESCE(a.priority, 0),
	COALESCE(a.concurrency, 0),
	COALESCE(a.rate_multiplier, 1),
	COALESCE(a.credentials::text, '')
FROM accounts a
JOIN account_groups ag ON ag.account_id = a.id
WHERE ag.group_id = $1
	AND a.deleted_at IS NULL
	AND (a.expires_at IS NULL OR a.expires_at > NOW() OR COALESCE(a.auto_pause_on_expired, false) = false)
ORDER BY ag.priority ASC, a.priority ASC, a.id ASC`

	rows, err := r.db.QueryContext(ctx, query, groupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var accounts []Sub2APIAccount
	for rows.Next() {
		account := Sub2APIAccount{GroupID: groupID}
		var err error
		switch {
		case len(columns) >= 11:
			err = rows.Scan(
				&account.ID, &account.Name, &account.Platform, &account.Type,
				&account.Status, &account.Schedulable, &account.GroupPriority,
				&account.AccountPriority, &account.Concurrency, &account.RateMultiplier,
				&account.Credentials,
			)
		case len(columns) == 10:
			// Compatibility for tests/fixtures created while account type was the
			// only newly projected field. Production always uses the query above.
			err = rows.Scan(
				&account.ID, &account.Name, &account.Platform, &account.Type,
				&account.Status, &account.Schedulable, &account.AccountPriority,
				&account.Concurrency, &account.RateMultiplier, &account.Credentials,
			)
			account.GroupPriority = account.AccountPriority
		default:
			// Legacy fixtures omitted account type and exposed one native priority.
			err = rows.Scan(
				&account.ID, &account.Name, &account.Platform, &account.Status,
				&account.Schedulable, &account.AccountPriority, &account.Concurrency,
				&account.RateMultiplier, &account.Credentials,
			)
			account.GroupPriority = account.AccountPriority
		}
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func EstimateOfficialUSDFromUsageLog(actualCost, totalCost, accountRateMultiplier sql.NullFloat64) float64 {
	if actualCost.Valid && actualCost.Float64 > 0 {
		return actualCost.Float64
	}
	if totalCost.Valid && totalCost.Float64 > 0 && accountRateMultiplier.Valid && accountRateMultiplier.Float64 > 0 {
		return totalCost.Float64 / accountRateMultiplier.Float64
	}
	return 0
}
