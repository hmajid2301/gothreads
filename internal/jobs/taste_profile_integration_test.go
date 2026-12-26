package jobs_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationTasteProfileRefresh_NightlyPerUser(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	summarizer := mocks.NewMockTasteSummarizer(t)
	handler := jobs.NewJobHandler()
	handler.Register(processors.TasteProfileRefreshUserKind, &processors.TasteProfileRefresh{
		Svc:    service.NewTasteProfileService(service.TasteProfileServiceInput{Store: taste, Summarizer: summarizer}),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	alice, bob, quiet := createUser(t, pool), createUser(t, pool), createUser(t, pool)
	aliceCtx, bobCtx := userCtx(t, alice), userCtx(t, bob)
	seedSkippedOutfit(t, aliceCtx, skippedOutfitSeed{Pool: pool, Taste: taste, UserID: alice, Name: "Office Monday"})
	seedSkippedOutfit(t, bobCtx, skippedOutfitSeed{Pool: pool, Taste: taste, UserID: bob, Name: "Black tie"})
	_, err := taste.SaveTasteSummary(bobCtx, "- I hate ties")
	require.NoError(t, err)
	summarizer.EXPECT().SummarizeTaste(mock.Anything, ai.TasteSummaryInput{Facts: []string{"Suggested outfits skipped 3 or more times: Office Monday (3 times)"}}).
		Return([]string{"You keep skipping Office Monday."}, nil).Once()
	summarizer.EXPECT().SummarizeTaste(mock.Anything, ai.TasteSummaryInput{Facts: []string{"Suggested outfits skipped 3 or more times: Black tie (3 times)"}}).
		Return([]string{"You skip black tie."}, nil).Once()

	for _, id := range []uuid.UUID{alice, bob, quiet, alice} {
		require.NoError(t, handler.Work(t.Context(), storequeue.JobArgs{JobKind: processors.TasteProfileRefreshUserKind, UserID: id.String()}))
	}

	aliceProfile, err := taste.GetTasteProfile(aliceCtx)
	require.NoError(t, err)
	assert.Equal(t, "- You keep skipping Office Monday.", aliceProfile.Summary)
	assert.Equal(t, 3, aliceProfile.SignalCount)
	assert.Equal(t, []service.TasteCount{{Label: "Office Monday", Count: 3}}, aliceProfile.Facts.SkippedOutfits)

	bobProfile, err := taste.GetTasteProfile(bobCtx)
	require.NoError(t, err)
	assert.Equal(t, "- I hate ties", bobProfile.Summary)
	assert.Equal(t, "- You skip black tie.", bobProfile.PendingSummary)

	quietProfile, err := taste.GetTasteProfile(userCtx(t, quiet))
	require.NoError(t, err)
	assert.Equal(t, service.TasteProfile{}, quietProfile)
}

func userCtx(t *testing.T, userID uuid.UUID) context.Context {
	t.Helper()
	return identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
}

type skippedOutfitSeed struct {
	Pool   *pgxpool.Pool
	Taste  *store.TasteStore
	UserID uuid.UUID
	Name   string
}

func seedSkippedOutfit(t *testing.T, ctx context.Context, in skippedOutfitSeed) {
	t.Helper()

	var outfitID uuid.UUID
	require.NoError(t, in.Pool.QueryRow(ctx, `INSERT INTO outfits (user_id, name) VALUES ($1, $2) RETURNING id`, in.UserID, in.Name).Scan(&outfitID))
	skip := service.TasteSignal{Kind: service.TasteSkipSuggestion, OutfitID: outfitID, Weight: 1}
	require.NoError(t, in.Taste.InsertTasteSignals(ctx, []service.TasteSignal{skip, skip, skip}))
}
