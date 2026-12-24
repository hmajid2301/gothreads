package processors_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/service/outfitformula"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationOutfitGapsMatchCount(t *testing.T) {
	t.Parallel()

	env := newGapsEnv(t)
	env.addItems(t, []service.CreateItemInput{
		{Name: "White tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Name: "Grey tee", Category: "Tops", ColorSwatch: "Grey", Formality: "casual"},
		{Name: "Blue oxford", Category: "Tops", ColorSwatch: "Blue", Formality: "smart_casual"},
		{Name: "Black jeans", Category: "Bottoms", ColorSwatch: "Black", Formality: "casual"},
		{Name: "White trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
		{Name: "Brown boots", Category: "Shoes", ColorSwatch: "Brown", Formality: "smart_casual"},
	})
	items, err := env.items.ListItems(env.ctx)
	require.NoError(t, err)
	before, err := env.formula.Count(env.ctx, items)
	require.NoError(t, err)
	after, err := env.formula.Count(env.ctx, append(items, service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Navy chinos", Category: "Bottoms", ColorSwatch: "Navy", Formality: "smart_casual",
	}))
	require.NoError(t, err)
	k := after.Valid - before.Valid
	require.Positive(t, k)

	got, err := env.svc.Gaps(env.ctx, service.GapScope{UserID: env.userID})
	require.NoError(t, err)

	var navy *service.Gap
	for i, g := range got.Gaps {
		if g.Slot == outfitformula.SlotBottom && g.Formality == "smart_casual" {
			navy = &got.Gaps[i]
		}
	}
	require.NotNil(t, navy, "the smart casual bottoms row")
	assert.Equal(t, k, navy.NewOutfits)
	assert.Contains(t, append([]string{navy.Swatch}, navy.AlsoIn...), "Navy", "navy is the lead or an equal chip")
	assert.LessOrEqual(t, len(got.Gaps), service.MaxGaps)
}

func TestIntegrationOutfitGapsRankingLifecycle(t *testing.T) {
	t.Parallel()

	env := newGapsEnv(t)
	env.addItems(t, []service.CreateItemInput{
		{Name: "White tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Name: "Blue oxford", Category: "Tops", ColorSwatch: "Blue", Formality: "smart_casual"},
		{Name: "White shirt", Category: "Tops", ColorSwatch: "White", Formality: "smart"},
		{Name: "Black jeans", Category: "Bottoms", ColorSwatch: "Black", Formality: "casual"},
		{Name: "Stone chinos", Category: "Bottoms", ColorSwatch: "Beige", Formality: "smart_casual"},
		{Name: "White trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
		{Name: "Brown loafers", Category: "Shoes", ColorSwatch: "Brown", Formality: "smart"},
	})
	scope := service.GapScope{UserID: env.userID}

	require.NoError(t, env.svc.EnqueueRanking(env.ctx, scope))
	running, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	assert.True(t, running.Ranking.Running)

	jobs, err := env.jobs.ListRecentJobsByKind(env.ctx, env.userID, service.OutfitGapsRankJobKind, 5)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	assert.False(t, jobs[0].HasResource, "whole-wardrobe rankings have no resource")
	riverJob := fetchStoredJob(t, env.ctx, env.pool, jobs[0].RiverJobID)
	envelope := decodeEnvelope(t, riverJob.Args)
	assert.Equal(t, "ai", riverJob.Queue)
	assert.Equal(t, service.OutfitGapsRankJobKind, envelope.Kind)
	raw, err := json.Marshal(envelope.Payload)
	require.NoError(t, err)

	lastKey := running.Gaps[min(len(running.Gaps), 10)-1].Key
	env.ranker.EXPECT().RankGaps(mock.Anything, mock.Anything).Return([]ai.RankedGap{{Key: lastKey, Name: "Navy chinos", Reason: "Pairs with every top."}}, nil).Once()
	processor := &jobprocessors.OutfitGapsRank{Svc: env.svc}
	require.NoError(t, processor.Process(env.ctx, raw))

	fresh, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	assert.False(t, fresh.Ranking.Running)
	assert.False(t, fresh.Ranking.Stale)
	require.NotNil(t, fresh.Ranking.RankedAt)
	assert.Equal(t, lastKey, fresh.Gaps[0].Key)
	assert.Equal(t, "Navy chinos", fresh.Gaps[0].Name)

	env.addItems(t, []service.CreateItemInput{{Name: "Navy chinos", Category: "Bottoms", ColorSwatch: "Navy", Formality: "smart_casual"}})
	stale, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	assert.True(t, stale.Ranking.Stale)
}

type gapsEnv struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	userID  uuid.UUID
	items   *service.ItemService
	formula *service.OutfitFormulaService
	jobs    *appstore.ItemUploadStore
	ranker  *mocks.MockGapRanker
	svc     *service.OutfitGapsService
}

func newGapsEnv(t *testing.T) gapsEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	userID := createProcessorUser(t, pool)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	env := gapsEnv{
		ctx:     identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true}),
		pool:    pool,
		userID:  userID,
		items:   gothreadstest.NewItemService(pool),
		formula: service.NewOutfitFormulaService(appstore.NewSettingsStore(db.New(pool)), appstore.NewColourOverrideStore(pool)),
		jobs:    appstore.NewItemUploadStore(db.New(pool)),
		ranker:  mocks.NewMockGapRanker(t),
	}
	env.svc = service.NewOutfitGapsService(service.OutfitGapsServiceInput{
		Items: env.items, Formula: env.formula, Wishlist: appstore.NewWishlistStore(pool), Ranker: env.ranker,
		Jobs: env.jobs, Dispatcher: jobprocessors.NewJobEnqueuer(pool, queue),
	})
	return env
}

func (e gapsEnv) addItems(t *testing.T, items []service.CreateItemInput) {
	t.Helper()

	for _, item := range items {
		_, err := e.items.CreateItem(e.ctx, e.userID, item)
		require.NoError(t, err)
	}
}
