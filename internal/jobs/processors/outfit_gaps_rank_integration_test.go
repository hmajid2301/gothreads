package processors_test

import (
	"context"
	"encoding/json"
	"slices"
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

func TestIntegrationOutfitGapsCollectionScope(t *testing.T) {
	t.Parallel()

	env := newGapsEnv(t)
	members := env.addItems(t, []service.CreateItemInput{
		{Name: "White tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Name: "Black jeans", Category: "Bottoms", ColorSwatch: "Black", Formality: "casual"},
		{Name: "White trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
	})
	env.addItems(t, []service.CreateItemInput{
		{Name: "Grey tee", Category: "Tops", ColorSwatch: "Grey", Formality: "casual"},
		{Name: "Navy jeans", Category: "Bottoms", ColorSwatch: "Navy", Formality: "casual"},
		{Name: "Blue oxford", Category: "Tops", ColorSwatch: "Blue", Formality: "smart_casual"},
		{Name: "Brown boots", Category: "Shoes", ColorSwatch: "Brown", Formality: "smart_casual"},
	})
	collectionID := env.createCollection(t, members)
	scope := service.GapScope{UserID: env.userID, CollectionID: &collectionID}

	got, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	whole, err := env.svc.Gaps(env.ctx, service.GapScope{UserID: env.userID})
	require.NoError(t, err)

	require.NotEmpty(t, got.Gaps)
	assert.NotEqual(t, whole.Gaps, got.Gaps)
	before, err := env.formula.Count(env.ctx, members)
	require.NoError(t, err)
	for _, g := range got.Gaps {
		after, err := env.formula.Count(env.ctx, append(slices.Clone(members), gapItem(g)))
		require.NoError(t, err)
		assert.Equal(t, after.Valid-before.Valid, g.NewOutfits, g.Key)
	}
}

func TestIntegrationOutfitGapsCollectionScopeOtherUser(t *testing.T) {
	t.Parallel()

	env := newGapsEnv(t)
	otherID := createProcessorUser(t, env.pool)
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: otherID, IsAuthenticated: true})
	collection, err := env.collections.Create(otherCtx, service.CreateCollectionInput{UserID: otherID, Name: "Theirs"})
	require.NoError(t, err)

	_, err = env.svc.Gaps(env.ctx, service.GapScope{UserID: env.userID, CollectionID: &collection.ID})

	require.ErrorIs(t, err, service.ErrCollectionNotFound)
}

func TestIntegrationOutfitGapsCollectionRankingLifecycle(t *testing.T) {
	t.Parallel()

	env := newGapsEnv(t)
	members := env.addItems(t, []service.CreateItemInput{
		{Name: "White tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Name: "Black jeans", Category: "Bottoms", ColorSwatch: "Black", Formality: "casual"},
		{Name: "White trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
	})
	env.addItems(t, []service.CreateItemInput{{Name: "Blue oxford", Category: "Tops", ColorSwatch: "Blue", Formality: "smart_casual"}})
	collectionID := env.createCollection(t, members)
	scope := service.GapScope{UserID: env.userID, CollectionID: &collectionID}

	require.NoError(t, env.svc.EnqueueRanking(env.ctx, scope))
	running, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	assert.True(t, running.Ranking.Running)

	jobs, err := env.jobs.ListRecentJobsByKind(env.ctx, env.userID, service.OutfitGapsRankJobKind, 5)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	assert.True(t, jobs[0].HasResource)
	assert.Equal(t, "collection", jobs[0].ResourceType)
	assert.Equal(t, collectionID, jobs[0].ResourceID)
	envelope := decodeEnvelope(t, fetchStoredJob(t, env.ctx, env.pool, jobs[0].RiverJobID).Args)
	raw, err := json.Marshal(envelope.Payload)
	require.NoError(t, err)

	lastKey := running.Gaps[min(len(running.Gaps), 10)-1].Key
	env.ranker.EXPECT().RankGaps(mock.Anything, mock.Anything).Return([]ai.RankedGap{{Key: lastKey, Name: "White chinos", Reason: "Fits the capsule."}}, nil).Once()
	require.NoError(t, (&jobprocessors.OutfitGapsRank{Svc: env.svc}).Process(env.ctx, raw))

	fresh, err := env.svc.Gaps(env.ctx, scope)
	require.NoError(t, err)
	assert.False(t, fresh.Ranking.Stale)
	require.NotNil(t, fresh.Ranking.RankedAt)
	assert.Equal(t, lastKey, fresh.Gaps[0].Key)
	assert.Equal(t, "White chinos", fresh.Gaps[0].Name)

	whole, err := env.svc.Gaps(env.ctx, service.GapScope{UserID: env.userID})
	require.NoError(t, err)
	assert.Nil(t, whole.Ranking.RankedAt, "a collection ranking doesn't apply to the whole wardrobe")
	assert.False(t, whole.Ranking.Running)
}

type gapsEnv struct {
	ctx         context.Context
	pool        *pgxpool.Pool
	userID      uuid.UUID
	items       *service.ItemService
	formula     *service.OutfitFormulaService
	jobs        *appstore.ItemUploadStore
	ranker      *mocks.MockGapRanker
	collections *service.CollectionService
	svc         *service.OutfitGapsService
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
	env.collections = service.NewCollectionService(service.NewCollectionServiceInput{
		Store: appstore.NewCollectionStore(pool), Items: env.items, Formula: env.formula,
	})
	env.svc = service.NewOutfitGapsService(service.OutfitGapsServiceInput{
		Items: env.items, Collections: env.collections, Formula: env.formula, Wishlist: appstore.NewWishlistStore(pool), Ranker: env.ranker,
		Jobs: env.jobs, Dispatcher: jobprocessors.NewJobEnqueuer(pool, queue),
	})
	return env
}

func (e gapsEnv) addItems(t *testing.T, items []service.CreateItemInput) []service.Item {
	t.Helper()

	created := make([]service.Item, 0, len(items))
	for _, item := range items {
		got, err := e.items.CreateItem(e.ctx, e.userID, item)
		require.NoError(t, err)
		created = append(created, got)
	}
	return created
}

func (e gapsEnv) createCollection(t *testing.T, members []service.Item) uuid.UUID {
	t.Helper()

	ids := make([]uuid.UUID, 0, len(members))
	for _, item := range members {
		ids = append(ids, item.ID)
	}
	collection, err := e.collections.Create(e.ctx, service.CreateCollectionInput{UserID: e.userID, Name: "Capsule", ItemIDs: ids})
	require.NoError(t, err)
	return collection.ID
}

func gapItem(g service.Gap) service.Item {
	category := map[outfitformula.Slot]string{
		outfitformula.SlotTop: "Tops", outfitformula.SlotBottom: "Bottoms", outfitformula.SlotDress: "Dresses", outfitformula.SlotShoes: "Shoes",
	}[g.Slot]
	return service.Item{ID: uuid.Must(uuid.NewV7()), Name: g.Name, Category: category, ColorSwatch: g.Swatch, Formality: g.Formality}
}
