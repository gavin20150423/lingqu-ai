package medialibrary

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"time"
)

var ErrAccess = errors.New("素材流量确认已过期或发生变化，请重新确认")

// AccessQuote is bound to a single immutable asset, its owner and the action.
// Pending quotes do not reserve quota. A confirmed quote allows retries at zero cost.
type AccessQuote struct {
	ID        string    `json:"access_id"`
	Purpose   string    `json:"purpose"`
	Size      int64     `json:"size_bytes"`
	Free      int64     `json:"free_bytes"`
	Traffic   int64     `json:"traffic_bytes"`
	Paid      int64     `json:"paid_bytes"`
	Cost      float64   `json:"cost"`
	Remaining int64     `json:"remaining_bytes"`
	Expires   time.Time `json:"expires_at"`
	Confirmed bool      `json:"confirmed"`
	Direct    bool      `json:"direct"`
}

type terms struct {
	period, tier                    string
	revision, free, remaining, paid int64
	cost                            float64
}

// Cumulative rounding (8 decimal balance places) keeps the cost of many small
// files equal to one large file. Four-decimal pricing, decimal GB.
func charge(prior, n int64, rate float64) float64 {
	if n <= 0 {
		return 0
	}
	const divisor = 100000
	units := int64(math.Round(rate * 10000))
	carry := (prior%divisor*units + divisor/2) % divisor
	return float64(n/divisor*units+(n%divisor*units+carry)/divisor) / 1e8
}

func identity(a Asset) string {
	if a.Job != "" {
		return "video:" + a.Job
	}
	return "asset:" + a.ID
}

// Both previewing the terms and confirming them use the same calculation and
// the same per-user lock. A previous release may still have in-flight transfers.
func accessTerms(ctx context.Context, tx *sql.Tx, uid int64, a Asset, purpose string, u Usage) (terms, error) {
	t := terms{period: u.Period, tier: u.Tier, revision: u.revision}
	if a.Job != "" && purpose != "reference" {
		var granted int64
		var pending bool
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(free_bytes),0),COALESCE(bool_or(finalized_at IS NULL),false)
 FROM media_transfers WHERE user_id=$1 AND identity_key=$2 AND purpose=$3 AND free_bytes>0 AND `+active, uid, identity(a), purpose).Scan(&granted, &pending)
		if err != nil {
			return t, err
		}
		if pending {
			return t, ErrBusy
		}
		t.free = max(int64(0), a.Size-granted)
	}
	included := max(int64(0), u.Traffic-u.Transferred)
	traffic := a.Size - t.free
	t.remaining = max(int64(0), included-traffic)
	t.paid = max(int64(0), traffic-included)
	if t.paid == 0 {
		return t, nil
	}
	if !u.Enabled || !u.Allow || u.Rate <= 0 {
		return t, ErrTraffic
	}
	var busy bool
	var prior int64
	var balance float64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(bool_or(finalized_at IS NULL AND traffic_bytes>0),false),
 COALESCE(sum(paid_bytes) FILTER (WHERE rate=$3),0),(SELECT balance FROM users WHERE id=$1)
 FROM media_transfers WHERE user_id=$1 AND period=$2 AND `+active, uid, u.Period, u.Rate).Scan(&busy, &prior, &balance)
	if err != nil {
		return t, err
	}
	if busy {
		return t, ErrBusy
	}
	t.cost = charge(prior, t.paid, u.Rate)
	if t.cost+u.Cost > u.Cap+1e-9 || balance < t.cost {
		return t, ErrCap
	}
	return t, nil
}

func readOffer(ctx context.Context, tx *sql.Tx, a Asset, purpose string) (AccessQuote, terms, error) {
	q := AccessQuote{Size: a.Size, Purpose: purpose, Direct: a.Backend == "tos"}
	var t terms
	err := tx.QueryRowContext(ctx, `SELECT access_id,expires_at,confirmed,period,tier,revision,free_bytes,remaining_bytes,paid_bytes,cost
 FROM media_access_quotes WHERE asset_id=$1 AND purpose=$2 AND expires_at>clock_timestamp()`, a.ID, purpose).
		Scan(&q.ID, &q.Expires, &q.Confirmed, &t.period, &t.tier, &t.revision, &t.free, &t.remaining, &t.paid, &t.cost)
	return q, t, err
}

func (l *Library) Quote(ctx context.Context, uid int64, id, purpose string) (AccessQuote, error) {
	var empty AccessQuote
	if purpose != "play" && purpose != "download" && purpose != "reference" {
		return empty, ErrInput
	}
	tx, err := l.lock(ctx, uid)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	a, err := scan(tx.QueryRowContext(ctx, `SELECT `+fields+` FROM media_assets WHERE user_id=$1 AND id=$2 FOR SHARE`, uid, id))
	if err != nil {
		return empty, err
	}
	u, err := l.usage(ctx, tx, uid)
	if err != nil {
		return empty, err
	}
	q, previous, err := readOffer(ctx, tx, a, purpose)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	if q.Confirmed {
		q.Remaining = max(int64(0), u.Traffic-u.Transferred)
		return q, tx.Commit()
	}
	t, err := accessTerms(ctx, tx, uid, a, purpose, u)
	if err != nil {
		return empty, err
	}
	q.Free, q.Traffic, q.Paid, q.Cost, q.Remaining = t.free, a.Size-t.free, t.paid, t.cost, t.remaining
	if q.ID == "" || previous != t {
		var idBytes [16]byte
		if _, err := rand.Read(idBytes[:]); err != nil {
			return empty, err
		}
		q.ID = hex.EncodeToString(idBytes[:])
		err = tx.QueryRowContext(ctx, `INSERT INTO media_access_quotes
 (asset_id,purpose,access_id,expires_at,period,tier,revision,free_bytes,remaining_bytes,paid_bytes,cost)
 VALUES($1,$2,$3,clock_timestamp()+interval '5 minutes',$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT(asset_id,purpose) DO UPDATE SET access_id=EXCLUDED.access_id,expires_at=EXCLUDED.expires_at,
 confirmed=false,period=EXCLUDED.period,tier=EXCLUDED.tier,revision=EXCLUDED.revision,free_bytes=EXCLUDED.free_bytes,
 remaining_bytes=EXCLUDED.remaining_bytes,paid_bytes=EXCLUDED.paid_bytes,cost=EXCLUDED.cost RETURNING expires_at`,
			a.ID, purpose, q.ID, t.period, t.tier, t.revision, t.free, t.remaining, t.paid, t.cost).Scan(&q.Expires)
		if err != nil {
			return empty, err
		}
	}
	return q, tx.Commit()
}

// CheckAccess rejects missing or stale permissions before any remote storage
// read. A GET can reuse a confirmed grant but can never authorize a debit.
func (l *Library) CheckAccess(ctx context.Context, uid int64, id, purpose, access string, allowPending bool) error {
	if len(access) != 32 {
		return ErrAccess
	}
	var ok bool
	err := l.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_access_quotes q JOIN media_assets a ON a.id=q.asset_id
 WHERE a.user_id=$1 AND a.id=$2 AND q.purpose=$3 AND q.access_id=$4 AND (q.confirmed OR $5) AND q.expires_at>clock_timestamp())`,
		uid, id, purpose, access, allowPending).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrAccess
	}
	return nil
}

// Confirm is called only once the store has supplied the first bytes. The
// ledger, optional balance debit and grant commit together, before delivery.
// Network retries and byte ranges do not extend the 5-minute window.
func (l *Library) Confirm(ctx context.Context, uid int64, id, purpose, access string) (float64, error) {
	return l.confirm(ctx, uid, id, purpose, access, nil)
}

func (l *Library) confirm(ctx context.Context, uid int64, id, purpose, access string, direct *DirectLimits) (float64, error) {
	tx, err := l.lock(ctx, uid)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	a, err := scan(tx.QueryRowContext(ctx, `SELECT `+fields+` FROM media_assets WHERE user_id=$1 AND id=$2 FOR SHARE`, uid, id))
	if err != nil {
		return 0, err
	}
	q, offer, err := readOffer(ctx, tx, a, purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAccess
	}
	if err != nil {
		return 0, err
	}
	if access != q.ID {
		return 0, ErrAccess
	}
	if direct == nil {
		if a.Backend != "local" {
			return 0, ErrAccess
		}
	} else {
		if a.Backend != "tos" {
			return 0, ErrAccess
		}
		if direct.Revision > 0 {
			// An admin may disable delivery or rotate the credentials while
			// a storage HEAD request is in flight. Recheck before any debit.
			var current int64
			err := tx.QueryRowContext(ctx, `SELECT revision FROM media_storage_settings WHERE singleton FOR SHARE`).Scan(&current)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && current != direct.Revision) {
				return 0, ErrAccess
			}
			if err != nil {
				return 0, err
			}
		}
		// Include retries and grants. Stale prices or failed charges roll back
		// the issue together with the ledger and any balance change.
		if err := issueDirect(ctx, tx, uid, a.Size, direct.UserDailyGB*GB); err != nil {
			return 0, err
		}
	}
	if q.Confirmed {
		return 0, tx.Commit()
	}
	u, err := l.usage(ctx, tx, uid)
	if err != nil {
		return 0, err
	}
	t, err := accessTerms(ctx, tx, uid, a, purpose, u)
	if err != nil {
		return 0, err
	}
	if t != offer {
		return 0, ErrAccess
	}
	if t.cost > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance-$2,updated_at=now() WHERE id=$1 AND balance>=$2 AND deleted_at IS NULL`, uid, t.cost)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, ErrCap
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE media_access_quotes SET confirmed=true,expires_at=clock_timestamp()+interval '5 minutes'
 WHERE access_id=$1 AND asset_id=$2 AND purpose=$3 AND expires_at>clock_timestamp()`, access, a.ID, purpose)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n != 1 {
		return 0, ErrAccess
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO media_transfers
 (user_id,period,identity_key,purpose,free_bytes,traffic_bytes,paid_bytes,rate,cost,access_id,finalized_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now())`, uid, t.period, identity(a), purpose, t.free, a.Size-t.free, t.paid, u.Rate, t.cost, access)
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return t.cost, nil
}
