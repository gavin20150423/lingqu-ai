package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/lib/pq"
)

// The old AFTER trigger can turn an existing manual binding into an
// automatic one on conflict. Capture and restore just the flag in the same
// transaction. The original key, priority and creation date stay intact.
type BindingGuard struct {
	id                string
	group             bool
	manual, automatic []int64
}

func LockBindings(ctx context.Context, tx *sql.Tx, id string, group bool) (*BindingGuard, error) {
	query := `SELECT group_id,coalesce(auto_managed,false) FROM account_groups WHERE account_id=$1 ORDER BY group_id FOR UPDATE`
	if group {
		query = `SELECT account_id,coalesce(auto_managed,false) FROM account_groups WHERE group_id=$1 ORDER BY account_id FOR UPDATE`
	}
	rows, err := tx.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	g := &BindingGuard{id: id, group: group}
	for rows.Next() {
		var key int64
		var automatic bool
		if err := rows.Scan(&key, &automatic); err != nil {
			return nil, err
		}
		if automatic {
			g.automatic = append(g.automatic, key)
		} else {
			g.manual = append(g.manual, key)
		}
	}
	return g, rows.Err()
}

var ErrBindingChange = errors.New("would change group membership")

func (g *BindingGuard) Restore(ctx context.Context, tx *sql.Tx, allowChanges bool) error {
	if g == nil {
		return nil
	}
	if len(g.manual) > 0 {
		q := `UPDATE account_groups SET auto_managed=false WHERE account_id=$1 AND group_id=ANY($2::bigint[]) AND auto_managed`
		if g.group {
			q = `UPDATE account_groups SET auto_managed=false WHERE group_id=$1 AND account_id=ANY($2::bigint[]) AND auto_managed`
		}
		if _, err := tx.ExecContext(ctx, q, g.id, pq.Array(g.manual)); err != nil {
			return err
		}
	}
	if g.group {
		// The legacy group trigger inserts newly qualifying rows but omits
		// removal of rows that exceed a newly lowered ceiling.
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_groups b USING accounts a,groups g
 WHERE b.account_id=a.id AND b.group_id=g.id AND g.id=$1 AND b.auto_managed
 AND g.auto_assign_accounts_by_rate AND g.auto_assign_max_rate IS NOT NULL
 AND dynamic_rate_group_effective_rate(a.id,a.rate_multiplier)>g.auto_assign_max_rate`, g.id); err != nil {
			return err
		}
	}
	current, err := LockBindings(ctx, tx, g.id, g.group)
	if err != nil {
		return err
	}
	if !slices.Equal(current.manual, g.manual) || (!allowChanges && !slices.Equal(current.automatic, g.automatic)) {
		return ErrBindingChange
	}
	return nil
}
