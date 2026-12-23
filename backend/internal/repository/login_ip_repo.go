package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type loginIPRepository struct{ db *sql.DB }

func NewLoginIPRepository(db *sql.DB) service.LoginIPRepository {
	return &loginIPRepository{db: db}
}

const loginIPColumns = `host(ip), status, source, reason, failures, blocked_at, updated_at, operator_id, note`

func scanLoginIP(row interface{ Scan(...any) error }) (service.LoginIPEntry, error) {
	var e service.LoginIPEntry
	err := row.Scan(&e.IP, &e.Status, &e.Source, &e.Reason, &e.Failures, &e.BlockedAt, &e.UpdatedAt, &e.OperatorID, &e.Note)
	return e, err
}

func (r *loginIPRepository) Status(ctx context.Context, ip string) (string, error) {
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT status FROM login_ip_rules WHERE ip=$1::inet`, ip).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return status, err
}

// Serialize updates even when the address has no rule yet. All app replicas
// lock the same canonical address, including manual releases and allowlisting.
func (r *loginIPRepository) update(ctx context.Context, ip string, fn func(*sql.Tx, string) error) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(host($1::inet), 257))`, ip); err != nil {
		return err
	}
	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM login_ip_rules WHERE ip=$1::inet`, ip).Scan(&status)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err = fn(tx, status); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *loginIPRepository) RecordFailure(ctx context.Context, ip string) (bool, error) {
	blocked := false
	err := r.update(ctx, ip, func(tx *sql.Tx, status string) error {
		if status == service.LoginIPAllowed || status == service.LoginIPBlocked {
			blocked = status == service.LoginIPBlocked
			return nil
		}
		// Bounded expiry work. Count using the exact sliding window even when
		// the cleanup batch does not yet include all the stale evidence.
		if _, err := tx.ExecContext(ctx, `DELETE FROM login_ip_failures WHERE id IN (
            SELECT id FROM login_ip_failures WHERE failed_at < now() - $1 * interval '1 minute'
            ORDER BY failed_at LIMIT 128 FOR UPDATE SKIP LOCKED
        )`, service.LoginIPWindowMinutes); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO login_ip_failures(ip) VALUES ($1::inet)`, ip); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_ip_failures
            WHERE ip=$1::inet AND failed_at >= statement_timestamp() - $2 * interval '1 minute'`, ip, service.LoginIPWindowMinutes).Scan(&count); err != nil {
			return err
		}
		if count < service.LoginIPThreshold {
			return nil
		}
		reason := fmt.Sprintf("%d 分钟内登录凭据累计验证失败 %d 次", service.LoginIPWindowMinutes, count)
		_, err := tx.ExecContext(ctx, `INSERT INTO login_ip_rules (ip,status,source,reason,failures,blocked_at,updated_at)
            VALUES ($1::inet,'blocked','automatic',$2,$3,statement_timestamp(),statement_timestamp())
            ON CONFLICT(ip) DO UPDATE SET status='blocked', source='automatic', reason=excluded.reason,
            failures=excluded.failures, blocked_at=excluded.blocked_at, updated_at=excluded.updated_at,
            operator_id=NULL, note=''`, ip, reason, count)
		if err != nil {
			return err
		}
		blocked = true
		_, err = tx.ExecContext(ctx, `DELETE FROM login_ip_failures WHERE ip=$1::inet`, ip)
		return err
	})
	return blocked && err == nil, err
}

func (r *loginIPRepository) Change(ctx context.Context, change service.LoginIPChange, operator int64) (service.LoginIPEntry, error) {
	var result service.LoginIPEntry
	err := r.update(ctx, change.IP, func(tx *sql.Tx, status string) error {
		var row *sql.Row
		switch change.Action {
		case "block":
			if status == service.LoginIPAllowed || status == service.LoginIPBlocked || change.Note == "" {
				return service.ErrLoginIPConflict
			}
			row = tx.QueryRowContext(ctx, `INSERT INTO login_ip_rules(ip,status,source,reason,operator_id,blocked_at,updated_at)
                VALUES($1::inet,'blocked','manual',$2,$3,statement_timestamp(),statement_timestamp())
                ON CONFLICT(ip) DO UPDATE SET status='blocked',source='manual', reason=excluded.reason, operator_id=excluded.operator_id,
                failures=0, blocked_at=excluded.blocked_at, updated_at=excluded.updated_at, note=''
                RETURNING `+loginIPColumns, change.IP, change.Note, operator)
		case "allow":
			if status == service.LoginIPAllowed {
				return service.ErrLoginIPConflict
			}
			row = tx.QueryRowContext(ctx, `INSERT INTO login_ip_rules(ip,status,source,note,operator_id,updated_at)
                VALUES($1::inet,'allowed','manual',$2,$3,statement_timestamp())
                ON CONFLICT(ip) DO UPDATE SET status='allowed', note=excluded.note, operator_id=excluded.operator_id,updated_at=excluded.updated_at
                RETURNING `+loginIPColumns, change.IP, change.Note, operator)
		case "unblock", "remove_allow":
			if (change.Action == "unblock" && status != service.LoginIPBlocked) ||
				(change.Action == "remove_allow" && status != service.LoginIPAllowed) {
				return service.ErrLoginIPConflict
			}
			row = tx.QueryRowContext(ctx, `UPDATE login_ip_rules SET status='released', note=$2,
                operator_id=$3,updated_at=statement_timestamp() WHERE ip=$1::inet RETURNING `+loginIPColumns, change.IP, change.Note, operator)
		default:
			return service.ErrLoginIPConflict
		}
		var err error
		result, err = scanLoginIP(row)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM login_ip_failures WHERE ip=$1::inet`, change.IP)
		return err
	})
	return result, err
}

func (r *loginIPRepository) List(ctx context.Context, status, search string, page, size int) (service.LoginIPPage, error) {
	out := service.LoginIPPage{Page: page, PageSize: size, Items: []service.LoginIPEntry{}, Counts: map[string]int64{}}
	var blocked, allowed, released int64
	err := r.db.QueryRowContext(ctx, `SELECT
        COUNT(*) FILTER (WHERE status='blocked'), COUNT(*) FILTER (WHERE status='allowed'),
        COUNT(*) FILTER (WHERE status='released'),
        COUNT(*) FILTER (WHERE status=$1 AND ($2='' OR strpos(host(ip),lower($2))>0))
        FROM login_ip_rules`, status, search).Scan(&blocked, &allowed, &released, &out.Total)
	if err != nil {
		return out, err
	}
	out.Counts[service.LoginIPBlocked] = blocked
	out.Counts[service.LoginIPAllowed] = allowed
	out.Counts[service.LoginIPReleased] = released
	rows, err := r.db.QueryContext(ctx, `SELECT `+loginIPColumns+` FROM login_ip_rules
        WHERE status=$1 AND ($2='' OR strpos(host(ip),lower($2))>0)
        ORDER BY updated_at DESC,ip LIMIT $3 OFFSET $4`, status, search, size, (page-1)*size)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		item, err := scanLoginIP(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}
