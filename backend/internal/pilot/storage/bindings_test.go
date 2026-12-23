package storage

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestBindingGuardPreservesManualAndChecksPermission(t *testing.T) {
	for _, group := range []bool{false, true} {
		db, m, err := sqlmock.New()
		require.NoError(t, err)
		m.ExpectBegin()
		tx, err := db.Begin()
		require.NoError(t, err)
		m.ExpectQuery("SELECT .* FROM account_groups .* FOR UPDATE").WithArgs("5").WillReturnRows(
			sqlmock.NewRows([]string{"id", "auto_managed"}).AddRow(12, false).AddRow(19, true))
		g, err := LockBindings(t.Context(), tx, "5", group)
		require.NoError(t, err)
		m.ExpectExec("UPDATE account_groups SET auto_managed=false").WithArgs("5", "{12}").WillReturnResult(sqlmock.NewResult(0, 1))
		if group {
			m.ExpectExec("DELETE FROM account_groups .*dynamic_rate_group_effective_rate").WithArgs("5").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		m.ExpectQuery("SELECT .* FROM account_groups .* FOR UPDATE").WithArgs("5").WillReturnRows(
			sqlmock.NewRows([]string{"id", "auto_managed"}).AddRow(12, false))
		err = g.Restore(t.Context(), tx, group)
		if group {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrBindingChange)
		}
		m.ExpectRollback()
		require.NoError(t, tx.Rollback())
		m.ExpectClose()
		require.NoError(t, db.Close())
		require.NoError(t, m.ExpectationsWereMet())
	}
}
