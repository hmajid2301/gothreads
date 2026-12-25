package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationStylistStoreConversationLifecycle(t *testing.T) {
	t.Parallel()

	env := newStylistStoreEnv(t)

	first := env.createConversation(t, "Interview outfit")
	second := env.createConversation(t, "Weekend brunch")

	latest, err := env.store.LatestConversation(env.ctx, env.owner)
	require.NoError(t, err)
	assert.Equal(t, second.ID, latest.ID)

	itemID := uuid.Must(uuid.NewV7())
	_, err = env.store.AddMessage(env.ctx, service.AddStylistMessageInput{
		UserID: env.owner, ConversationID: first.ID, Role: service.StylistRoleUser,
		Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: "What for Thursday?"}},
	})
	require.NoError(t, err)
	reply, err := env.store.AddMessage(env.ctx, service.AddStylistMessageInput{
		UserID: env.owner, ConversationID: first.ID, Role: service.StylistRoleAssistant,
		Parts: []service.StylistPart{
			{Kind: service.StylistPartProse, Text: "Try "},
			{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{itemID}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, service.StylistRoleAssistant, reply.Role)

	latest, err = env.store.LatestConversation(env.ctx, env.owner)
	require.NoError(t, err)
	assert.Equal(t, first.ID, latest.ID, "adding a message bumps updated_at")
	assert.True(t, latest.UpdatedAt.After(first.UpdatedAt))

	all, err := env.store.ListConversations(env.ctx, service.ListConversationsInput{UserID: env.owner, Limit: 10})
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, []uuid.UUID{first.ID, second.ID}, []uuid.UUID{all[0].ID, all[1].ID})

	msgs, err := env.store.ListMessages(env.ctx, service.ListStylistMessagesInput{UserID: env.owner, ConversationID: first.ID, Limit: 50})
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	assert.Equal(t, service.StylistRoleUser, msgs[0].Role)
	assert.Equal(t, []service.StylistPart{
		{Kind: service.StylistPartProse, Text: "Try "},
		{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{itemID}},
	}, msgs[1].Parts)

	lastOne, err := env.store.ListMessages(env.ctx, service.ListStylistMessagesInput{UserID: env.owner, ConversationID: first.ID, Limit: 1})
	require.NoError(t, err)
	require.Len(t, lastOne, 1)
	assert.Equal(t, reply.ID, lastOne[0].ID, "the limit keeps the newest messages")

	renamed, err := env.store.RenameConversation(env.ctx, service.RenameConversationInput{UserID: env.owner, ID: first.ID, Title: "Thursday interview"})
	require.NoError(t, err)
	assert.Equal(t, "Thursday interview", renamed.Title)

	require.NoError(t, env.store.DeleteConversation(env.ctx, env.owner, first.ID))
	_, err = env.store.GetConversation(env.ctx, env.owner, first.ID)
	require.ErrorIs(t, err, service.ErrConversationNotFound)
	require.ErrorIs(t, env.store.DeleteConversation(env.ctx, env.owner, first.ID), service.ErrConversationNotFound)

	var orphans int
	require.NoError(t, env.pool.QueryRow(env.ctx, `SELECT count(*) FROM stylist_messages WHERE conversation_id = $1`, first.ID).Scan(&orphans))
	assert.Zero(t, orphans, "deleting a conversation deletes its messages")
}

func TestIntegrationStylistStoreLatestNone(t *testing.T) {
	t.Parallel()

	env := newStylistStoreEnv(t)

	_, err := env.store.LatestConversation(env.ctx, env.owner)
	require.ErrorIs(t, err, service.ErrConversationNotFound)
}

func TestIntegrationStylistStoreSearch(t *testing.T) {
	t.Parallel()

	env := newStylistStoreEnv(t)
	interview := env.createConversation(t, "Interview outfit")
	brunch := env.createConversation(t, "Weekend plans")
	env.addProse(t, brunch.ID, service.StylistRoleUser, "Something for BRUNCH on Sunday")
	env.addProse(t, brunch.ID, service.StylistRoleAssistant, "Linen shirt and 100% cotton chinos")
	rainy := env.createConversation(t, "Rainy_day ideas")

	stranger := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), stranger)
	theirs, err := env.store.CreateConversation(strangerCtx, stranger, "Brunch with friends")
	require.NoError(t, err)

	tests := []struct {
		name  string
		query string
		want  []uuid.UUID
	}{
		{name: "title match is case-insensitive", query: "interview", want: []uuid.UUID{interview.ID}},
		{name: "user message text", query: "brunch", want: []uuid.UUID{brunch.ID}},
		{name: "assistant message text", query: "linen", want: []uuid.UUID{brunch.ID}},
		{name: "percent is literal", query: "100%", want: []uuid.UUID{brunch.ID}},
		{name: "underscore matches itself", query: "y_d", want: []uuid.UUID{rainy.ID}},
		{name: "underscore is not a wildcard", query: "d_p", want: nil},
		{name: "no match", query: "tuxedo", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.store.ListConversations(env.ctx, service.ListConversationsInput{UserID: env.owner, Query: tt.query, Limit: 10})
			require.NoError(t, err)

			var ids []uuid.UUID
			for _, c := range got {
				ids = append(ids, c.ID)
			}
			assert.Equal(t, tt.want, ids)
			assert.NotContains(t, ids, theirs.ID)
		})
	}
}

func TestIntegrationStylistStoreUserScoping(t *testing.T) {
	t.Parallel()

	env := newStylistStoreEnv(t)
	mine := env.createConversation(t, "Mine")
	env.addProse(t, mine.ID, service.StylistRoleUser, "hello")

	stranger := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), stranger)
	_, err := env.store.CreateConversation(strangerCtx, stranger, "Theirs")
	require.NoError(t, err)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "list", run: func(t *testing.T) {
			got, err := env.store.ListConversations(strangerCtx, service.ListConversationsInput{UserID: stranger, Limit: 10})
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, "Theirs", got[0].Title)
		}},
		{name: "get", run: func(t *testing.T) {
			_, err := env.store.GetConversation(strangerCtx, stranger, mine.ID)
			require.ErrorIs(t, err, service.ErrConversationNotFound)
		}},
		{name: "get with the owner's id but a stranger's session", run: func(t *testing.T) {
			_, err := env.store.GetConversation(strangerCtx, env.owner, mine.ID)
			require.ErrorIs(t, err, service.ErrConversationNotFound)
		}},
		{name: "rename", run: func(t *testing.T) {
			_, err := env.store.RenameConversation(strangerCtx, service.RenameConversationInput{UserID: stranger, ID: mine.ID, Title: "Hacked"})
			require.ErrorIs(t, err, service.ErrConversationNotFound)
		}},
		{name: "delete", run: func(t *testing.T) {
			require.ErrorIs(t, env.store.DeleteConversation(strangerCtx, stranger, mine.ID), service.ErrConversationNotFound)
		}},
		{name: "add message", run: func(t *testing.T) {
			_, err := env.store.AddMessage(strangerCtx, service.AddStylistMessageInput{
				UserID: stranger, ConversationID: mine.ID, Role: service.StylistRoleUser,
				Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: "sneaky"}},
			})
			require.ErrorIs(t, err, service.ErrConversationNotFound)
		}},
		{name: "list messages", run: func(t *testing.T) {
			got, err := env.store.ListMessages(strangerCtx, service.ListStylistMessagesInput{UserID: stranger, ConversationID: mine.ID, Limit: 50})
			require.NoError(t, err)
			assert.Empty(t, got)
		}},
		{name: "raw insert into someone else's conversation", run: func(t *testing.T) {
			_, err := env.pool.Exec(strangerCtx, `INSERT INTO stylist_messages (conversation_id, user_id, role) VALUES ($1, $2, 'user')`, mine.ID, stranger)
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, "42501", pgErr.Code)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}

	got, err := env.store.ListMessages(env.ctx, service.ListStylistMessagesInput{UserID: env.owner, ConversationID: mine.ID, Limit: 50})
	require.NoError(t, err)
	assert.Len(t, got, 1, "the owner's conversation is untouched")
}

type stylistStoreEnv struct {
	pool  *pgxpool.Pool
	store *store.StylistStore
	owner uuid.UUID
	ctx   context.Context
}

func newStylistStoreEnv(t *testing.T) stylistStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	return stylistStoreEnv{
		pool:  pool,
		store: store.NewStylistStore(db.New(pool)),
		owner: owner,
		ctx:   authContext(t.Context(), owner),
	}
}

func (e stylistStoreEnv) createConversation(t *testing.T, title string) service.StylistConversation {
	t.Helper()

	c, err := e.store.CreateConversation(e.ctx, e.owner, title)
	require.NoError(t, err)
	return c
}

func (e stylistStoreEnv) addProse(t *testing.T, conversationID uuid.UUID, role service.StylistRole, text string) {
	t.Helper()

	_, err := e.store.AddMessage(e.ctx, service.AddStylistMessageInput{
		UserID: e.owner, ConversationID: conversationID, Role: role,
		Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: text}},
	})
	require.NoError(t, err)
}
