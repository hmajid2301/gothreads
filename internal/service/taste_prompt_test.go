package service_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitTasteProfilePromptTaste(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prompt  service.TastePrompt
		err     error
		want    string
		wantLog bool
	}{
		{name: "enabled with a summary", prompt: service.TastePrompt{Summary: tasteFixture, Enabled: true}, want: tasteFixture},
		{name: "trims the summary", prompt: service.TastePrompt{Summary: "\n  - Navy  \n", Enabled: true}, want: "- Navy"},
		{name: "turned off in settings", prompt: service.TastePrompt{Summary: tasteFixture}},
		{name: "blank summary", prompt: service.TastePrompt{Summary: " \n ", Enabled: true}},
		{name: "store error leaves the prompt alone", err: assert.AnError, wantLog: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockTasteProfileStore(t)
			store.EXPECT().GetTastePrompt(mock.Anything).Return(tt.prompt, tt.err)
			var logs bytes.Buffer
			svc := service.NewTasteProfileService(service.TasteProfileServiceInput{Store: store, Logger: slog.New(slog.NewTextHandler(&logs, nil))})

			got := svc.PromptTaste(t.Context())

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantLog, bytes.Contains(logs.Bytes(), []byte("taste profile for prompt unavailable")))
		})
	}
}

func TestUnitTasteProfileView(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		profile   service.TasteProfile
		profErr   error
		prompt    service.TastePrompt
		promptErr error
		want      service.TasteProfileView
		wantErr   bool
	}{
		{
			name:    "profile with the setting",
			profile: service.TasteProfile{Summary: tasteFixture, SignalCount: 4},
			prompt:  service.TastePrompt{Summary: tasteFixture, Enabled: true},
			want:    service.TasteProfileView{Profile: service.TasteProfile{Summary: tasteFixture, SignalCount: 4}, Enabled: true},
		},
		{
			name:    "turned off",
			profile: service.TasteProfile{Summary: tasteFixture},
			prompt:  service.TastePrompt{Summary: tasteFixture},
			want:    service.TasteProfileView{Profile: service.TasteProfile{Summary: tasteFixture}},
		},
		{name: "profile error", profErr: assert.AnError, wantErr: true},
		{name: "setting error", promptErr: assert.AnError, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockTasteProfileStore(t)
			store.EXPECT().GetTasteProfile(mock.Anything).Return(tt.profile, tt.profErr)
			if tt.profErr == nil {
				store.EXPECT().GetTastePrompt(mock.Anything).Return(tt.prompt, tt.promptErr)
			}

			got, err := service.NewTasteProfileService(service.TasteProfileServiceInput{Store: store}).Profile(t.Context())

			if tt.wantErr {
				require.ErrorIs(t, err, assert.AnError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitTasteReachesPrompts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(t *testing.T, taste service.TastePrompter) string
	}{
		{name: "stylist chat", run: stylistTaste},
		{name: "outfit suggest", run: outfitSuggestTaste},
		{name: "gap rank", run: gapRankTaste},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			taste := mocks.NewMockTastePrompter(t)
			taste.EXPECT().PromptTaste(mock.Anything).Return(tasteFixture)

			assert.Equal(t, tasteFixture, tt.run(t, taste))
		})
		t.Run(tt.name+" without a taste source", func(t *testing.T) {
			t.Parallel()

			assert.Empty(t, tt.run(t, nil))
		})
	}
}

func stylistTaste(t *testing.T, taste service.TastePrompter) string {
	t.Helper()
	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"}}, nil)
	store := mocks.NewMockStylistStore(t)
	store.EXPECT().ListMessages(mock.Anything, mock.Anything).Return(nil, nil)
	styler := mocks.NewMockStyler(t)
	var got string
	styler.EXPECT().StreamChat(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.ChatInput) (*ai.ChatStream, error) {
		got = in.Taste
		return &ai.ChatStream{}, nil
	})
	in := service.StylistServiceInput{Items: items, Styler: styler, Store: store, Taste: taste, Now: time.Now}

	_, err := service.NewStylistService(in).Stream(t.Context(), service.StylistTurn{UserID: uuid.Must(uuid.NewV7()), ConversationID: uuid.Must(uuid.NewV7()), Message: "dress me"})
	require.NoError(t, err)
	return got
}

func outfitSuggestTaste(t *testing.T, taste service.TastePrompter) string {
	t.Helper()
	svc, _, itemLister, suggester, _ := newTestOutfitService(t)
	svc.WithTaste(taste)
	itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Oxford", Category: "Tops"}}, nil)
	var got string
	suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
		got = in.Taste
		return ai.OutfitSuggestion{}, nil
	})

	_, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{Category: "Tops"})
	require.NoError(t, err)
	return got
}

func gapRankTaste(t *testing.T, taste service.TastePrompter) string {
	t.Helper()
	userID := uuid.Must(uuid.NewV7())
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := uuid.Must(uuid.NewV7())
	deps := newGapDepsWithTaste(t, taste)
	deps.items.EXPECT().ListItems(mock.Anything).Return(gapWardrobe(), nil)
	deps.jobs.EXPECT().MarkJobProcessing(ctx, jobID).Return(nil)
	deps.jobs.EXPECT().GetJob(ctx, userID, jobID).Return(service.JobSnapshot{ID: jobID, Payload: []byte(`{"gaps":[{"key":"bottoms|Navy|casual","slot":"bottoms","swatch":"Navy","formality":"casual","new_outfits":3}]}`)}, nil)
	var got string
	deps.ranker.EXPECT().RankGaps(ctx, mock.Anything).RunAndReturn(func(_ context.Context, in ai.RankGapsInput) ([]ai.RankedGap, error) {
		got = in.Taste
		return nil, nil
	})
	deps.jobs.EXPECT().MarkJobCompleted(ctx, mock.Anything).Return(nil)

	require.NoError(t, deps.svc.ProcessRanking(ctx, jobID))
	return got
}

func newGapDepsWithTaste(t *testing.T, taste service.TastePrompter) gapDeps {
	t.Helper()
	formula := mocks.NewMockGapFormula(t)
	formula.EXPECT().Prepare(mock.Anything, mock.Anything).RunAndReturn(prepareGaps).Maybe()
	d := gapDeps{
		items:       mocks.NewMockItemLister(t),
		collections: mocks.NewMockGapCollections(t),
		wishlist:    mocks.NewMockGapWishlist(t),
		ranker:      mocks.NewMockGapRanker(t),
		jobs:        mocks.NewMockGapJobStore(t),
		dispatcher:  mocks.NewMockGapRankingDispatcher(t),
	}
	d.svc = service.NewOutfitGapsService(service.OutfitGapsServiceInput{
		Items: d.items, Collections: d.collections, Formula: formula, Wishlist: d.wishlist, Ranker: d.ranker, Jobs: d.jobs, Dispatcher: d.dispatcher, Taste: taste,
	})
	return d
}

const tasteFixture = "- You lean towards navy\n- You skip loafers"
