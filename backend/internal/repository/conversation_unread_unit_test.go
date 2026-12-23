package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAdminConversationUnread(t *testing.T) {
	users, client := newUserEntRepo(t)
	ctx := context.Background()
	repo := NewConversationRepository(client)
	addThread := func(email string) int64 {
		user := &service.User{Email: email, PasswordHash: "hash", Role: service.RoleUser, Status: service.StatusActive}
		require.NoError(t, users.Create(ctx, user))
		thread, err := client.SupportThread.Create().SetUserID(user.ID).Save(ctx)
		require.NoError(t, err)
		return thread.ID
	}
	addMessage := func(threadID int64, sender string) int64 {
		msg, err := client.SupportMessage.Create().SetThreadID(threadID).SetSenderType(sender).SetContent("test").Save(ctx)
		require.NoError(t, err)
		err = client.SupportThread.UpdateOneID(threadID).SetLastMessageID(msg.ID).SetLastMessageSenderType(sender).Exec(ctx)
		require.NoError(t, err)
		return msg.ID
	}
	assertUnread := func(threads, messages, latest int64) {
		t.Helper()
		summary, err := repo.AdminUnreadSummary(ctx)
		require.NoError(t, err)
		require.Equal(t, service.AdminConversationUnread{Count: threads, MessageCount: messages, LatestMessageID: latest}, summary)
	}
	a := addThread("first@example.com")
	b := addThread("second@example.com")
	addMessage(a, service.ConversationSenderTypeAdmin)
	assertUnread(0, 0, 0)
	first := addMessage(a, service.ConversationSenderTypeUser)
	second := addMessage(a, service.ConversationSenderTypeUser)
	addMessage(a, service.ConversationSenderTypeSystem)
	assertUnread(1, 2, second)
	third := addMessage(b, service.ConversationSenderTypeUser)
	assertUnread(2, 3, third)
	_, err := repo.MarkRead(ctx, a, service.ConversationSenderTypeAdmin, &first)
	require.NoError(t, err)
	assertUnread(2, 2, third)
	_, err = repo.MarkRead(ctx, a, service.ConversationSenderTypeAdmin, &second)
	require.NoError(t, err)
	_, err = repo.MarkRead(ctx, a, service.ConversationSenderTypeAdmin, &first)
	require.NoError(t, err)
	assertUnread(1, 1, third)
	_, err = repo.MarkRead(ctx, b, service.ConversationSenderTypeAdmin, nil)
	require.NoError(t, err)
	assertUnread(0, 0, 0)
}
