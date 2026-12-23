package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserMenuAdminSaveAndPublicRead(t *testing.T) {
	const saved = `{"visibility":{"videos":false,"account-share":false,"images":false},"order":["chat","usage","dashboard"]}`
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	rec := doUpdateSettings(t, h, map[string]any{
		"user_menu_config": map[string]any{
			"visibility": map[string]bool{"videos": false, "account-share": false, "images": false},
			"order":      []string{"chat", "usage", "dashboard"},
		},
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, saved, repo.values[service.SettingKeyUserMenuConfig])
	public, err := h.settingService.GetPublicSettings(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, saved, public.UserMenuConfig)

	// A client that predates the menu editor must leave the saved menu intact.
	other, _ := newStepUpSwitchTestHandler(t, repo.values)
	rec = doUpdateSettings(t, other, map[string]any{"registration_enabled": false}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	loaded, err := other.settingService.GetAllSettings(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, saved, loaded.UserMenuConfig)
}
