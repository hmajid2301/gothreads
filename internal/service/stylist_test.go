package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitStylistBuildContext(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	shirtID := uuid.Must(uuid.NewV7())
	jeansID := uuid.Must(uuid.NewV7())

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
		{ID: shirtID, Name: "Blue shirt", Category: "Tops", ColorSwatch: "Blue", Formality: "casual", Seasons: []string{"spring", "summer"}, WearCount: 5, Favourite: true},
		{ID: jeansID, Name: "Jeans", Category: "Bottoms", ColorSwatch: "Blue", Formality: "casual", InWash: true},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old coat", Category: "Outerwear", Archived: true},
		{ID: uuid.Must(uuid.NewV7()), Name: "Draft tee", Category: "Tops", IsDraft: true},
	}, nil)

	calendar := mocks.NewMockStylistCalendar(t)
	calendar.EXPECT().ListRange(mock.Anything, day, day.AddDate(0, 0, 7)).Return([]service.OutfitDay{
		{Day: day, Status: service.OutfitDayPlanned, OutfitName: "Work look", Occasions: []service.Occasion{{Name: "Meeting"}}},
	}, nil)

	weather := mocks.NewMockStylistWeather(t)
	weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{
		"2026-12-24": {Code: 0, TempMin: 5, TempMax: 12, PrecipChance: 10},
	}, nil)

	wishlist := mocks.NewMockStylistWishlist(t)
	wishlist.EXPECT().ListWants(mock.Anything).Return([]service.Want{
		{Name: "Leather jacket", Category: "Outerwear"},
	}, nil)

	gaps := mocks.NewMockStylistGaps(t)
	gaps.EXPECT().Gaps(mock.Anything, service.GapScope{UserID: userID}).Return(service.GapsResult{
		Gaps: []service.Gap{
			{Name: "Navy Bottoms · casual", NewOutfits: 3},
			{Name: "White Sneakers · smart", NewOutfits: 1},
		},
	}, nil)

	svc := service.NewStylistService(service.StylistServiceInput{
		Items: items, Calendar: calendar, Weather: weather, Wishlist: wishlist, Gaps: gaps, Now: func() time.Time { return now },
	})

	auckland := clock.WithLocation(t.Context(), clock.Resolve("Pacific/Auckland"))
	ctx, err := svc.BuildContext(auckland, userID)
	require.NoError(t, err)

	require.Len(t, ctx.Wardrobe, 2)
	assert.Equal(t, ai.ChatItem{ID: shirtID.String(), Name: "Blue shirt", Category: "Tops", Swatch: "Blue", Formality: "casual", Seasons: []string{"spring", "summer"}, WearCount: 5, Favourite: true}, ctx.Wardrobe[0])
	assert.Equal(t, ai.ChatItem{ID: jeansID.String(), Name: "Jeans", Category: "Bottoms", Swatch: "Blue", Formality: "casual", InWash: true}, ctx.Wardrobe[1])

	require.Len(t, ctx.Calendar, 1)
	assert.Equal(t, "2026-12-24", ctx.Calendar[0].Date)
	assert.Equal(t, "planned", ctx.Calendar[0].Status)
	assert.Equal(t, "Work look", ctx.Calendar[0].OutfitName)
	assert.Equal(t, []string{"Meeting"}, ctx.Calendar[0].Occasions)

	assert.Equal(t, "2026-12-24: Clear 5–12°C (10% rain)\n", ctx.Weather)

	require.Len(t, ctx.Wishlist, 1)
	assert.Equal(t, ai.ChatWant{Name: "Leather jacket", Category: "Outerwear"}, ctx.Wishlist[0])

	require.Len(t, ctx.Gaps, 2)
	assert.Equal(t, ai.ChatGap{Description: "Navy Bottoms · casual", NewOutfits: 3}, ctx.Gaps[0])
	assert.Equal(t, ai.ChatGap{Description: "White Sneakers · smart", NewOutfits: 1}, ctx.Gaps[1])
}

func TestUnitStylistBuildContext_EmptyWardrobe(t *testing.T) {
	t.Parallel()

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil)

	svc := service.NewStylistService(service.StylistServiceInput{Items: items, Now: time.Now})

	_, err := svc.BuildContext(t.Context(), uuid.Must(uuid.NewV7()))
	require.ErrorIs(t, err, service.ErrEmptyWardrobe)
}

func TestUnitStylistBeginTurn(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	existing := uuid.Must(uuid.NewV7())
	created := uuid.Must(uuid.NewV7())
	messageID := uuid.Must(uuid.NewV7())
	question := []service.StylistPart{{Kind: service.StylistPartProse, Text: "dress me"}}

	tests := []struct {
		name         string
		in           service.BeginTurnInput
		setup        func(store *mocks.MockStylistStore)
		wantErr      error
		wantConvo    uuid.UUID
		wantNewConvo bool
	}{
		{
			name: "no conversation starts one titled from the message",
			in:   service.BeginTurnInput{UserID: userID, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().CreateConversation(mock.Anything, userID, "dress me").Return(service.StylistConversation{ID: created}, nil)
				store.EXPECT().AddMessage(mock.Anything, service.AddStylistMessageInput{UserID: userID, ConversationID: created, Role: service.StylistRoleUser, Parts: question}).
					Return(service.StylistMessage{ID: messageID}, nil)
			},
			wantConvo:    created,
			wantNewConvo: true,
		},
		{
			name: "a given conversation gets the message",
			in:   service.BeginTurnInput{UserID: userID, ConversationID: existing, Latest: true, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().AddMessage(mock.Anything, service.AddStylistMessageInput{UserID: userID, ConversationID: existing, Role: service.StylistRoleUser, Parts: question}).
					Return(service.StylistMessage{ID: messageID}, nil)
			},
			wantConvo: existing,
		},
		{
			name: "latest appends to the most recent conversation",
			in:   service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().LatestConversation(mock.Anything, userID).Return(service.StylistConversation{ID: existing}, nil)
				store.EXPECT().AddMessage(mock.Anything, service.AddStylistMessageInput{UserID: userID, ConversationID: existing, Role: service.StylistRoleUser, Parts: question}).
					Return(service.StylistMessage{ID: messageID}, nil)
			},
			wantConvo: existing,
		},
		{
			name: "latest with no conversations starts one",
			in:   service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().LatestConversation(mock.Anything, userID).Return(service.StylistConversation{}, service.ErrConversationNotFound)
				store.EXPECT().CreateConversation(mock.Anything, userID, "dress me").Return(service.StylistConversation{ID: created}, nil)
				store.EXPECT().AddMessage(mock.Anything, service.AddStylistMessageInput{UserID: userID, ConversationID: created, Role: service.StylistRoleUser, Parts: question}).
					Return(service.StylistMessage{ID: messageID}, nil)
			},
			wantConvo:    created,
			wantNewConvo: true,
		},
		{
			name: "someone else's conversation is not found",
			in:   service.BeginTurnInput{UserID: userID, ConversationID: existing, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().AddMessage(mock.Anything, mock.Anything).Return(service.StylistMessage{}, service.ErrConversationNotFound)
			},
			wantErr: service.ErrConversationNotFound,
		},
		{
			name: "latest lookup failure is returned",
			in:   service.BeginTurnInput{UserID: userID, Latest: true, Message: "dress me"},
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().LatestConversation(mock.Anything, userID).Return(service.StylistConversation{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockStylistStore(t)
			tt.setup(store)
			svc := service.NewStylistService(service.StylistServiceInput{Store: store, Now: time.Now})

			turn, err := svc.BeginTurn(t.Context(), tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.NotEqual(t, uuid.Nil, turn.ID)
			assert.Equal(t, tt.wantConvo, turn.ConversationID)
			assert.Equal(t, tt.wantNewConvo, turn.NewConversation)
			assert.Equal(t, messageID, turn.MessageID)

			taken, err := svc.TakeTurn(t.Context(), turn.ID)
			require.NoError(t, err)
			assert.Equal(t, turn, taken)
		})
	}
}

func TestUnitStylistTurnLifecycle(t *testing.T) {
	t.Parallel()

	now := time.Now()
	store := mocks.NewMockStylistStore(t)
	store.EXPECT().CreateConversation(mock.Anything, mock.Anything, mock.Anything).Return(service.StylistConversation{ID: uuid.Must(uuid.NewV7())}, nil)
	store.EXPECT().AddMessage(mock.Anything, mock.Anything).Return(service.StylistMessage{ID: uuid.Must(uuid.NewV7())}, nil)
	svc := service.NewStylistService(service.StylistServiceInput{Store: store, Now: func() time.Time { return now }})

	userID := uuid.Must(uuid.NewV7())
	turn, err := svc.BeginTurn(t.Context(), service.BeginTurnInput{UserID: userID, Message: "what should I wear tomorrow"})
	require.NoError(t, err)

	got, err := svc.TakeTurn(t.Context(), turn.ID)
	require.NoError(t, err)
	assert.Equal(t, userID, got.UserID)
	assert.Equal(t, "what should I wear tomorrow", got.Message)

	_, err = svc.TakeTurn(t.Context(), turn.ID)
	require.ErrorIs(t, err, service.ErrTurnNotFound)
}

func TestUnitStylistTurnExpires(t *testing.T) {
	t.Parallel()

	now := time.Now()
	store := mocks.NewMockStylistStore(t)
	store.EXPECT().CreateConversation(mock.Anything, mock.Anything, mock.Anything).Return(service.StylistConversation{ID: uuid.Must(uuid.NewV7())}, nil)
	store.EXPECT().AddMessage(mock.Anything, mock.Anything).Return(service.StylistMessage{ID: uuid.Must(uuid.NewV7())}, nil)
	svc := service.NewStylistService(service.StylistServiceInput{Store: store, Now: func() time.Time { return now }})

	turn, err := svc.BeginTurn(t.Context(), service.BeginTurnInput{UserID: uuid.Must(uuid.NewV7()), Message: "hi"})
	require.NoError(t, err)

	now = now.Add(6 * time.Minute)

	_, err = svc.TakeTurn(t.Context(), turn.ID)
	require.ErrorIs(t, err, service.ErrTurnNotFound)
}

func TestUnitStylistStream(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	conversationID := uuid.Must(uuid.NewV7())
	questionID := uuid.Must(uuid.NewV7())
	shirt := uuid.Must(uuid.NewV7())
	jeans := uuid.Must(uuid.NewV7())

	prose := func(role service.StylistRole, text string) service.StylistMessage {
		return service.StylistMessage{ID: uuid.Must(uuid.NewV7()), Role: role, Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: text}}}
	}
	question := service.StylistMessage{ID: questionID, Role: service.StylistRoleUser, Parts: []service.StylistPart{{Kind: service.StylistPartProse, Text: "dress me"}}}

	var eleven []service.StylistMessage
	var lastTen []ai.ChatMessage
	for i := range 11 {
		role, chatRole := service.StylistRoleUser, ai.ChatRoleUser
		if i%2 == 1 {
			role, chatRole = service.StylistRoleAssistant, ai.ChatRoleAssistant
		}
		text := fmt.Sprintf("message %d", i)
		eleven = append(eleven, prose(role, text))
		if i > 0 {
			lastTen = append(lastTen, ai.ChatMessage{Role: chatRole, Content: text})
		}
	}

	tests := []struct {
		name        string
		messages    []service.StylistMessage
		wantHistory []ai.ChatMessage
	}{
		{
			name:        "first question has no history",
			messages:    []service.StylistMessage{question},
			wantHistory: []ai.ChatMessage{},
		},
		{
			name: "outfit parts are written back as markers",
			messages: []service.StylistMessage{
				prose(service.StylistRoleUser, "what for Thursday?"),
				{ID: uuid.Must(uuid.NewV7()), Role: service.StylistRoleAssistant, Parts: []service.StylistPart{
					{Kind: service.StylistPartProse, Text: "Try "},
					{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{shirt, jeans}},
					{Kind: service.StylistPartProse, Text: " for the office."},
				}},
				question,
			},
			wantHistory: []ai.ChatMessage{
				{Role: ai.ChatRoleUser, Content: "what for Thursday?"},
				{Role: ai.ChatRoleAssistant, Content: fmt.Sprintf("Try [[outfit: %s,%s]] for the office.", shirt, jeans)},
			},
		},
		{
			name:        "keeps the last ten messages",
			messages:    append(append([]service.StylistMessage{}, eleven...), question),
			wantHistory: lastTen,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemLister(t)
			items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
				{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
			}, nil)

			store := mocks.NewMockStylistStore(t)
			store.EXPECT().ListMessages(mock.Anything, service.ListStylistMessagesInput{UserID: userID, ConversationID: conversationID, Limit: 11}).
				Return(tt.messages, nil)

			styler := mocks.NewMockStyler(t)
			styler.EXPECT().StreamChat(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, in ai.ChatInput) (*ai.ChatStream, error) {
					assert.Equal(t, "dress me", in.Message)
					assert.Len(t, in.Context.Wardrobe, 1)
					assert.Equal(t, tt.wantHistory, in.History)
					return &ai.ChatStream{}, nil
				})

			svc := service.NewStylistService(service.StylistServiceInput{Items: items, Styler: styler, Store: store, Now: time.Now})

			stream, err := svc.Stream(t.Context(), service.StylistTurn{
				UserID: userID, ConversationID: conversationID, MessageID: questionID, Message: "dress me",
			})
			require.NoError(t, err)
			assert.NotNil(t, stream)
		})
	}
}

func TestUnitStylistSaveReply(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	conversationID := uuid.Must(uuid.NewV7())
	parts := []service.StylistPart{{Kind: service.StylistPartProse, Text: "Try this"}}

	tests := []struct {
		name    string
		parts   []service.StylistPart
		setup   func(store *mocks.MockStylistStore)
		wantErr error
	}{
		{
			name:  "saves the reply as an assistant message",
			parts: parts,
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().AddMessage(mock.Anything, service.AddStylistMessageInput{
					UserID: userID, ConversationID: conversationID, Role: service.StylistRoleAssistant, Parts: parts,
				}).Return(service.StylistMessage{}, nil)
			},
		},
		{
			name:  "an empty reply is not saved",
			setup: func(*mocks.MockStylistStore) {},
		},
		{
			name:  "store errors are returned",
			parts: parts,
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().AddMessage(mock.Anything, mock.Anything).Return(service.StylistMessage{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockStylistStore(t)
			tt.setup(store)
			svc := service.NewStylistService(service.StylistServiceInput{Store: store, Now: time.Now})

			err := svc.SaveReply(t.Context(), service.SaveReplyInput{UserID: userID, ConversationID: conversationID, Parts: tt.parts})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitStylistConversation(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	id := uuid.Must(uuid.NewV7())
	messages := []service.StylistMessage{{ID: uuid.Must(uuid.NewV7()), Role: service.StylistRoleUser}}
	tee := uuid.Must(uuid.NewV7())
	jeans := uuid.Must(uuid.NewV7())
	replyID := uuid.Must(uuid.NewV7())
	legacy := []service.StylistMessage{{ID: replyID, Role: service.StylistRoleAssistant, Parts: []service.StylistPart{
		{Kind: service.StylistPartProse, Text: fmt.Sprintf("Try this: [[%s, %s]] for Thursday with your **Jeans**", tee, jeans)},
		{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{jeans}},
		{Kind: service.StylistPartProse, Text: fmt.Sprintf(" or **Tee** [[%s]].", tee)},
	}}}

	tests := []struct {
		name    string
		setup   func(store *mocks.MockStylistStore)
		want    []service.StylistMessage
		wantErr error
	}{
		{
			name: "returns the conversation with its last 50 messages",
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().GetConversation(mock.Anything, userID, id).Return(service.StylistConversation{ID: id, Title: "Thursday"}, nil)
				store.EXPECT().ListMessages(mock.Anything, service.ListStylistMessagesInput{UserID: userID, ConversationID: id, Limit: 50}).Return(messages, nil)
			},
			want: messages,
		},
		{
			name: "outfit markers saved as prose become outfit parts and single items fold back into prose",
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().GetConversation(mock.Anything, userID, id).Return(service.StylistConversation{ID: id, Title: "Thursday"}, nil)
				store.EXPECT().ListMessages(mock.Anything, service.ListStylistMessagesInput{UserID: userID, ConversationID: id, Limit: 50}).Return(legacy, nil)
			},
			want: []service.StylistMessage{{ID: replyID, Role: service.StylistRoleAssistant, Parts: []service.StylistPart{
				{Kind: service.StylistPartProse, Text: "Try this: "},
				{Kind: service.StylistPartOutfit, ItemIDs: []uuid.UUID{tee, jeans}},
				{Kind: service.StylistPartProse, Text: fmt.Sprintf(" for Thursday with your **Jeans** [[%s]] or **Tee** [[%s]].", jeans, tee)},
			}}},
		},
		{
			name: "someone else's conversation is not found",
			setup: func(store *mocks.MockStylistStore) {
				store.EXPECT().GetConversation(mock.Anything, userID, id).Return(service.StylistConversation{}, service.ErrConversationNotFound)
			},
			wantErr: service.ErrConversationNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockStylistStore(t)
			tt.setup(store)
			svc := service.NewStylistService(service.StylistServiceInput{Store: store, Now: time.Now})

			conversation, got, err := svc.Conversation(t.Context(), userID, id)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "Thursday", conversation.Title)
			assert.Equal(t, tt.want, got)
		})
	}
}
