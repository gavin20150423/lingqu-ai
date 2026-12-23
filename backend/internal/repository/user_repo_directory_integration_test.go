//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserRepo_AdminDirectory(t *testing.T) {
	tx := testEntTx(t)
	ctx := t.Context()
	client := tx.Client()
	repo := NewUserRepository(client, nil)
	var u1, u2, u3, u4, g1, g2, public, removed int64
	id := func(sql string, args ...any) int64 {
		t.Helper()
		rows, err := client.QueryContext(ctx, sql, args...)
		require.NoError(t, err)
		defer rows.Close()
		var result int64
		require.True(t, rows.Next())
		require.NoError(t, rows.Scan(&result))
		return result
	}
	const newGroup = "INSERT INTO groups (name,is_exclusive,status,deleted_at) VALUES ($1,$2,$3,$4) RETURNING id"
	g1 = id(newGroup, "admin-dir-active", true, "active", nil)
	g2 = id(newGroup, "admin-dir-off", true, "disabled", nil)
	public = id(newGroup, "admin-dir-public", false, "active", nil)
	removed = id(newGroup, "admin-dir-old", true, "active", time.Now())
	const newUser = "INSERT INTO users (email,password_hash) VALUES ($1,'fixture') RETURNING id"
	u1 = id(newUser, "admin-dir-1@example.com")
	u2 = id(newUser, "admin-dir-2@example.com")
	u3 = id(newUser, "admin-dir-3@example.com")
	u4 = id(newUser, "admin-dir-4@example.com")
	_, err := client.ExecContext(ctx, "INSERT INTO user_allowed_groups(user_id,group_id) VALUES ($1,$5),($1,$6),($1,$7),($2,$6),($3,$7),($4,$8)", u1, u2, u3, u4, g1, g2, public, removed)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "INSERT INTO media_archived_spend (user_id,amount) VALUES ($1,125.5),($2,510)", u1, u2)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "INSERT INTO media_members (user_id,tier,tier_mode) VALUES ($1,'vip','manual')", u3)
	require.NoError(t, err)
	yes, no := true, false
	page := func(f service.UserListFilters, n int, total int64, wantID int64) service.User {
		t.Helper()
		f.IncludeAdminDetails = true
		f.IncludeSubscriptions = &no
		f.Search = "admin-dir-"
		users, result, err := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: n, PageSize: 1, SortBy: "id", SortOrder: "asc"}, f)
		require.NoError(t, err)
		require.EqualValues(t, total, result.Total)
		if wantID == 0 {
			require.Empty(t, users)
			return service.User{}
		}
		require.Len(t, users, 1)
		require.Equal(t, wantID, users[0].ID)
		return users[0]
	}
	anyExclusive := service.UserListFilters{HasExclusiveGroup: &yes}
	u := page(anyExclusive, 1, 2, u1)
	require.Equal(t, "vip", u.MediaTier)
	require.Equal(t, 125.5, u.LifetimeSpend)
	require.Equal(t, []int64{g1, g2, public}, u.AllowedGroups)
	require.Equal(t, []service.UserExclusiveGroup{{ID: g1, Name: "admin-dir-active"}, {ID: g2, Name: "admin-dir-off"}}, u.ExclusiveGroups)
	require.Equal(t, "svip", page(anyExclusive, 2, 2, u2).MediaTier)
	page(anyExclusive, 3, 2, 0)
	page(service.UserListFilters{ExclusiveGroupID: g2, MediaTier: "svip"}, 1, 1, u2)
	page(service.UserListFilters{ExclusiveGroupID: public}, 1, 0, 0)
	page(service.UserListFilters{ExclusiveGroupID: removed}, 1, 0, 0)
	page(service.UserListFilters{MediaTier: "vip"}, 2, 2, u3)
	require.Equal(t, "vip", page(service.UserListFilters{HasExclusiveGroup: &no, MediaTier: "vip"}, 1, 1, u3).MediaTier)
	require.Empty(t, page(service.UserListFilters{HasExclusiveGroup: &no, MediaTier: "normal"}, 1, 1, u4).ExclusiveGroups)

}
