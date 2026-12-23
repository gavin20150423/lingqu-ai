package medialibrary

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
)

var ErrDirectLimit = errors.New("素材访问过于频繁或已达到今日保护上限，请稍后再试")

type DirectLimits struct {
	UserPerMinute int
	IPPerMinute   int
	UserDailyGB   int64
	Revision      int64
}

func (d DirectLimits) validate(uid int64, ip string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" || uid <= 0 ||
		d.UserPerMinute < 1 || d.UserPerMinute > 120 ||
		d.IPPerMinute < 1 || d.IPPerMinute > 1000 ||
		d.UserDailyGB < 1 || d.UserDailyGB > 10000 || d.Revision < 0 {
		return netip.Addr{}, ErrInput
	}
	return addr.Unmap(), nil
}

// Use the shared database clock and atomic row updates. A rolling 60-second
// window prevents a double burst across a fixed minute boundary. Denied
// requests do not extend the window, and lowering a limit applies immediately.
func takeDirectAttempt(ctx context.Context, tx *sql.Tx, bucket string, limit int) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO media_direct_windows AS w(bucket,attempts,touched_at)
 VALUES ($1,ARRAY[clock_timestamp()],clock_timestamp())
 ON CONFLICT (bucket) DO UPDATE SET
 attempts=ARRAY(SELECT t FROM unnest(w.attempts) AS ticks(t)
     WHERE t>clock_timestamp()-interval '60 seconds') || ARRAY[clock_timestamp()],
 touched_at=clock_timestamp()
 WHERE (SELECT count(*) FROM unnest(w.attempts) AS ticks(t)
     WHERE t>clock_timestamp()-interval '60 seconds') < $2`, bucket, limit)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

const directDay = `(statement_timestamp() AT TIME ZONE 'Asia/Shanghai')::date`

// blockDirect is only called before the first billable operation. Commit
// the attempt and denial counters, never a charge or a confirmed quote.
func blockDirect(ctx context.Context, tx *sql.Tx, uid int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO media_direct_daily AS d(user_id,day,blocked)
 VALUES ($1,`+directDay+`,1)
 ON CONFLICT (user_id) DO UPDATE SET day=excluded.day,
 issued=CASE WHEN d.day=excluded.day THEN d.issued ELSE 0 END,
 issued_bytes=CASE WHEN d.day=excluded.day THEN d.issued_bytes ELSE 0 END,
 blocked=CASE WHEN d.day=excluded.day THEN d.blocked+1 ELSE 1 END`, uid)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return ErrDirectLimit
}

// CheckDirectLimits runs after ownership and quote validation, before TOS I/O.
// Commit attempts independently so a failed HEAD or signature consumes one
// attempt without consuming daily signed bytes or the member's monthly quota.
func (l *Library) CheckDirectLimits(ctx context.Context, uid int64, ip string, size int64, limits DirectLimits) error {
	addr, err := limits.validate(uid, ip)
	if err != nil || size <= 0 {
		return ErrInput
	}
	tx, err := l.lock(ctx, uid)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Lock the user's window before the IP window so rotating IPs cannot
	// grow the table unboundedly.
	ok, err := takeDirectAttempt(ctx, tx, "u:"+strconv.FormatInt(uid, 10), limits.UserPerMinute)
	if err != nil {
		return err
	}
	if !ok {
		return blockDirect(ctx, tx, uid)
	}
	digest := sha256.Sum256(addr.AsSlice())
	ok, err = takeDirectAttempt(ctx, tx, "ip:"+hex.EncodeToString(digest[:]), limits.IPPerMinute)
	if err != nil {
		return err
	}
	// Only after the two windows are locked, sweep a bounded batch of stale
	// keys. Never wait for another replica's window while cleaning up.
	_, err = tx.ExecContext(ctx, `DELETE FROM media_direct_windows WHERE bucket IN (
 SELECT bucket FROM media_direct_windows WHERE touched_at < statement_timestamp()-interval '2 minutes'
 ORDER BY touched_at LIMIT 8 FOR UPDATE SKIP LOCKED)`)
	if err != nil {
		return err
	}
	if !ok {
		return blockDirect(ctx, tx, uid)
	}
	var used int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT issued_bytes FROM media_direct_daily
 WHERE user_id=$1 AND day=`+directDay+`),0)`, uid).Scan(&used)
	if err != nil {
		return err
	}
	if size > limits.UserDailyGB*GB-used {
		return blockDirect(ctx, tx, uid)
	}
	return tx.Commit()
}

// ConfirmDirect follows CheckDirectLimits and successful storage verification.
// The signature must remain server-side until this transaction commits.
func (l *Library) ConfirmDirect(ctx context.Context, uid int64, id, purpose, access, ip string, limits DirectLimits) (float64, error) {
	if _, err := limits.validate(uid, ip); err != nil {
		return 0, err
	}
	return l.confirm(ctx, uid, id, purpose, access, &limits)
}

// Recheck size and daily allowance at the point of issuance. Multiple valid
// preflights may be in flight, including requests using the same access ID.
func issueDirect(ctx context.Context, tx *sql.Tx, uid, size, capBytes int64) error {
	if size > capBytes {
		return blockDirect(ctx, tx, uid)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO media_direct_daily AS d(user_id,day,issued,issued_bytes)
 VALUES ($1,`+directDay+`,1,$2)
 ON CONFLICT (user_id) DO UPDATE SET day=excluded.day,
 issued=CASE WHEN d.day=excluded.day THEN d.issued+1 ELSE 1 END,
 issued_bytes=CASE WHEN d.day=excluded.day THEN d.issued_bytes+excluded.issued_bytes ELSE excluded.issued_bytes END,
 blocked=CASE WHEN d.day=excluded.day THEN d.blocked ELSE 0 END
 WHERE d.day<>excluded.day OR d.issued_bytes <= $3-excluded.issued_bytes`, uid, size, capBytes)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return blockDirect(ctx, tx, uid)
	}
	return nil
}

func (l *Library) DirectStats(ctx context.Context) (issued, blocked int64, err error) {
	err = l.DB.QueryRowContext(ctx, `SELECT COALESCE(sum(issued),0),COALESCE(sum(blocked),0)
 FROM media_direct_daily WHERE day=`+directDay).Scan(&issued, &blocked)
	return
}
