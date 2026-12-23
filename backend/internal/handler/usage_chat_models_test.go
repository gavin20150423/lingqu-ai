package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type chatKeyStub struct {
	key    *service.APIKey
	groups []service.Group
}

func (s chatKeyStub) GetByID(context.Context, int64) (*service.APIKey, error) {
	if s.key == nil {
		return nil, service.ErrAPIKeyNotFound
	}
	return s.key, nil
}

func (s chatKeyStub) GetAvailableGroups(context.Context, int64) ([]service.Group, error) {
	return s.groups, nil
}

func TestChatModelGroupAuthorization(t *testing.T) {
	ctx := context.Background()
	groupID := int64(9)
	active := service.APIKey{ID: 2, UserID: 7, Status: service.StatusActive, GroupID: &groupID}
	groups := []service.Group{{ID: groupID, Status: service.StatusActive}}
	group, err := authorizedChatGroup(ctx, chatKeyStub{&active, groups}, 7, 2)
	require.NoError(t, err)
	require.Equal(t, &groups[0], group)

	expired := time.Now().Add(-time.Minute)
	for name, mutate := range map[string]func(*service.APIKey){
		"other owner": func(k *service.APIKey) { k.UserID++ },
		"disabled":    func(k *service.APIKey) { k.Status = "disabled" },
		"expired":     func(k *service.APIKey) { k.ExpiresAt = &expired },
		"exhausted":   func(k *service.APIKey) { k.Quota, k.QuotaUsed = 1, 1 },
		"unbound":     func(k *service.APIKey) { k.GroupID = nil },
	} {
		t.Run(name, func(t *testing.T) {
			key := active
			mutate(&key)
			group, err := authorizedChatGroup(ctx, chatKeyStub{&key, groups}, 7, 2)
			require.NoError(t, err)
			require.Nil(t, group)
		})
	}
	for _, keys := range []chatKeyStub{
		{nil, groups},
		{&active, nil},
		{&active, []service.Group{{ID: groupID, Status: "disabled"}}},
		{&active, []service.Group{{ID: groupID + 1, Status: service.StatusActive}}},
	} {
		group, err := authorizedChatGroup(ctx, keys, 7, 2)
		require.NoError(t, err)
		require.Nil(t, group)
	}
}

func TestChatModelSelection(t *testing.T) {
	filter, ok := chatModelFilter([]string{"public", "private", " public ", "custom-1"})
	require.True(t, ok)
	catalog := []string{"public", "other", "custom-*", "public"}
	require.Equal(t, []string{"public"}, chatModelSelection(catalog, filter))
	require.Equal(t, []string{"other", "public"}, chatModelSelection(catalog, nil))
	require.Empty(t, chatModelSelection(catalog, map[string]bool{"private": true}))
	for _, raw := range [][]string{{" "}, {"bad\x00key"}, {strings.Repeat("x", 257)}, make([]string, 101)} {
		_, ok := chatModelFilter(raw)
		require.False(t, ok)
	}
}

func TestChatModelRejectsBadRequestsBeforeLookup(t *testing.T) {
	handler := (&UsageHandler{}).ChatModels(nil)
	for _, tc := range []struct {
		query  string
		userID int64
		status int
	}{
		{"api_key_id=2", 0, http.StatusUnauthorized},
		{"api_key_id=-2", 7, http.StatusBadRequest},
		{"api_key_id=2&api_key_id=3", 7, http.StatusBadRequest},
		{"api_key_id=2&model=", 7, http.StatusBadRequest},
		{"api_key_id=2" + strings.Repeat("&model=x", 101), 7, http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/usage/chat-models?"+tc.query, nil)
		if tc.userID > 0 {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: tc.userID})
		}
		handler(c)
		require.Equal(t, tc.status, rec.Code)
		require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	}
}
