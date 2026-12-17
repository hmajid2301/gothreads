package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationFitStoreSetItemFit(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)
	check, err := env.fit.CreateFitCheck(env.ctx, service.CreateFitCheckParams{ItemID: item.ID})
	require.NoError(t, err)

	require.NoError(t, env.fit.SetItemFit(env.ctx, service.SetItemFitParams{ItemID: item.ID, Level: service.FitBadly, SetBy: service.FitSetByAI, CheckID: check.ID}))
	got, err := env.items.GetItem(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.FitBadly, got.Fit.Level)
	assert.Equal(t, service.FitSetByAI, got.Fit.SetBy)
	assert.Equal(t, check.ID, got.Fit.CheckID)
	assert.False(t, got.Fit.SetAt.IsZero())

	require.NoError(t, env.fit.SetItemFit(env.ctx, service.SetItemFitParams{ItemID: item.ID, Level: service.FitWell, SetBy: service.FitSetByYou}))
	events, err := env.fit.ListFitEvents(env.ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.Equal(t, service.FitWell, events[0].Level)
	assert.Equal(t, service.FitSetByYou, events[0].SetBy)
	assert.Equal(t, service.FitBadly, events[1].Level)
	assert.Equal(t, check.ID, events[1].CheckID)

	require.NoError(t, env.fit.SetItemFit(env.ctx, service.SetItemFitParams{ItemID: item.ID, Level: service.FitNone}))
	got, err = env.items.GetItem(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, service.ItemFit{}, got.Fit)

	err = env.fit.SetItemFit(env.ctx, service.SetItemFitParams{ItemID: uuid.Must(uuid.NewV7()), Level: service.FitWell, SetBy: service.FitSetByYou})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func TestIntegrationFitStorePhotos(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)

	first, oldKey, err := env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseFront, ImageKey: "k/front-1.jpg"})
	require.NoError(t, err)
	assert.Empty(t, oldKey)
	assert.Equal(t, "/images/k/front-1.jpg", first.ImageURL)

	_, oldKey, err = env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseFront, ImageKey: "k/front-2.jpg"})
	require.NoError(t, err)
	assert.Equal(t, "k/front-1.jpg", oldKey)

	_, _, err = env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseBack, ImageKey: "k/back.jpg"})
	require.NoError(t, err)

	photos, err := env.fit.ListFitPhotos(env.ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, photos, 2)
	assert.Equal(t, service.FitPoseFront, photos[0].Pose)
	assert.Equal(t, "k/front-2.jpg", photos[0].ImageKey)
	assert.Equal(t, service.FitPoseBack, photos[1].Pose)

	key, err := env.fit.DeleteFitPhoto(env.ctx, item.ID, service.FitPoseFront)
	require.NoError(t, err)
	assert.Equal(t, "k/front-2.jpg", key)
	_, err = env.fit.DeleteFitPhoto(env.ctx, item.ID, service.FitPoseFront)
	require.ErrorIs(t, err, service.ErrNotFound)

	_, _, err = env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: uuid.Must(uuid.NewV7()), Pose: service.FitPoseFront, ImageKey: "x"})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func TestIntegrationFitStoreRules(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	rules := []service.FitRule{{Name: "Shoulders", Rule: "On the bone"}, {Name: "Sleeves", Rule: "At the wrist"}, {Name: "Hem", Rule: "At the belt"}}

	saved, err := env.fit.ReplaceFitRules(env.ctx, "Outerwear", rules)
	require.NoError(t, err)
	require.Len(t, saved, 3)
	_, err = env.fit.ReplaceFitRules(env.ctx, "Tops", rules[:1])
	require.NoError(t, err)

	list, err := env.fit.ListFitRules(env.ctx, "Outerwear")
	require.NoError(t, err)
	require.Len(t, list, 3)
	for i, r := range list {
		assert.Equal(t, i, r.Position)
		assert.Equal(t, "Outerwear", r.Category)
		assert.False(t, r.BuiltIn)
	}
	assert.Equal(t, "Sleeves", list[1].Name)

	_, err = env.fit.ReplaceFitRules(env.ctx, "Outerwear", rules[1:])
	require.NoError(t, err)
	list, err = env.fit.ListFitRules(env.ctx, "Outerwear")
	require.NoError(t, err)
	assert.Len(t, list, 2)
	tops, err := env.fit.ListFitRules(env.ctx, "Tops")
	require.NoError(t, err)
	assert.Len(t, tops, 1)
}

func TestIntegrationFitStoreGuides(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)
	other := createItem(t, env.ctx, env.items, env.userID)

	general, err := env.fit.CreateFitGuide(env.ctx, service.FitGuide{Category: "Outerwear", Kind: "link", URL: "https://example.com/fit", Title: "Bomber fit", Content: "Shoulders on the bone"})
	require.NoError(t, err)
	_, err = env.fit.CreateFitGuide(env.ctx, service.FitGuide{Category: "Outerwear", ItemID: item.ID, Kind: "photo", ImageKey: "k/ref.jpg", Title: "Reference"})
	require.NoError(t, err)

	forItem, err := env.fit.ListFitGuides(env.ctx, "Outerwear", item.ID)
	require.NoError(t, err)
	assert.Len(t, forItem, 2)
	assert.Equal(t, "/images/k/ref.jpg", forItem[1].ImageURL)
	forOther, err := env.fit.ListFitGuides(env.ctx, "Outerwear", other.ID)
	require.NoError(t, err)
	require.Len(t, forOther, 1)
	assert.Equal(t, "Shoulders on the bone", forOther[0].Content)

	got, err := env.fit.GetFitGuide(env.ctx, general.ID)
	require.NoError(t, err)
	assert.Equal(t, general, got)
	deleted, err := env.fit.DeleteFitGuide(env.ctx, general.ID)
	require.NoError(t, err)
	assert.Equal(t, general.ID, deleted.ID)
	_, err = env.fit.GetFitGuide(env.ctx, general.ID)
	require.ErrorIs(t, err, service.ErrFitGuideNotFound)
}

func TestIntegrationFitStoreChecks(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)
	jobID := uuid.Must(uuid.NewV7())
	rules := []service.FitRule{{Name: "Shoulders", Rule: "On the bone"}}

	check, err := env.fit.CreateFitCheck(env.ctx, service.CreateFitCheckParams{ItemID: item.ID, JobID: jobID, Rules: rules})
	require.NoError(t, err)
	assert.Equal(t, "pending", check.Status)
	assert.Equal(t, jobID, check.JobID)
	assert.Equal(t, "Shoulders", check.Rules[0].Name)

	x := 0.25
	findings := []service.FitFinding{{Rule: "Shoulders", Status: "issue", Direction: "tight", Note: "Pulls", Pose: service.FitPoseFront, X: &x}}
	require.NoError(t, env.fit.FinishFitCheck(env.ctx, service.FinishFitCheckParams{ID: check.ID, Status: "done", Level: service.FitBadly, Verdict: "Too tight", Tip: "Size up", Findings: findings}))
	err = env.fit.FinishFitCheck(env.ctx, service.FinishFitCheckParams{ID: check.ID, Status: "failed"})
	require.ErrorIs(t, err, service.ErrFitCheckState)

	got, err := env.fit.GetFitCheck(env.ctx, check.ID)
	require.NoError(t, err)
	assert.Equal(t, "done", got.Status)
	assert.Equal(t, service.FitBadly, got.Level)
	assert.Equal(t, "Too tight", got.Verdict)
	assert.Equal(t, findings, got.Findings)
	assert.NotNil(t, got.FinishedAt)

	_, err = env.fit.LatestSavedFitCheck(env.ctx, item.ID)
	require.ErrorIs(t, err, service.ErrFitCheckNotFound)

	err = env.fit.MarkFitCheck(env.ctx, service.MarkFitCheckParams{ID: check.ID, From: []string{"pending"}, To: "saved"})
	require.ErrorIs(t, err, service.ErrFitCheckState)
	require.NoError(t, env.fit.MarkFitCheck(env.ctx, service.MarkFitCheckParams{ID: check.ID, From: []string{"done"}, To: "saved"}))

	latest, err := env.fit.LatestSavedFitCheck(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, check.ID, latest.ID)

	_, err = env.fit.CreateFitCheck(env.ctx, service.CreateFitCheckParams{ItemID: uuid.Must(uuid.NewV7())})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func TestIntegrationFitStoreRLS(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)
	_, _, err := env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseFront, ImageKey: "k/a.jpg"})
	require.NoError(t, err)
	_, err = env.fit.ReplaceFitRules(env.ctx, "Outerwear", []service.FitRule{{Name: "A", Rule: "B"}})
	require.NoError(t, err)
	guide, err := env.fit.CreateFitGuide(env.ctx, service.FitGuide{Category: "Outerwear", Kind: "link", URL: "https://e.com", Title: "G"})
	require.NoError(t, err)
	check, err := env.fit.CreateFitCheck(env.ctx, service.CreateFitCheckParams{ItemID: item.ID})
	require.NoError(t, err)

	otherCtx := authContext(t.Context(), createUser(t, env.pool))
	photos, err := env.fit.ListFitPhotos(otherCtx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, photos)
	rules, err := env.fit.ListFitRules(otherCtx, "Outerwear")
	require.NoError(t, err)
	assert.Empty(t, rules)
	guides, err := env.fit.ListFitGuides(otherCtx, "Outerwear", uuid.Nil)
	require.NoError(t, err)
	assert.Empty(t, guides)
	_, err = env.fit.GetFitGuide(otherCtx, guide.ID)
	require.ErrorIs(t, err, service.ErrFitGuideNotFound)
	_, err = env.fit.GetFitCheck(otherCtx, check.ID)
	require.ErrorIs(t, err, service.ErrFitCheckNotFound)
	_, _, err = env.fit.UpsertFitPhoto(otherCtx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseBack, ImageKey: "k/b.jpg"})
	require.ErrorIs(t, err, service.ErrItemNotFound)
	err = env.fit.SetItemFit(otherCtx, service.SetItemFitParams{ItemID: item.ID, Level: service.FitWell, SetBy: service.FitSetByYou})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func TestIntegrationFitStoreCascade(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	item := createItem(t, env.ctx, env.items, env.userID)
	_, _, err := env.fit.UpsertFitPhoto(env.ctx, service.UpsertFitPhotoParams{ItemID: item.ID, Pose: service.FitPoseFront, ImageKey: "k/a.jpg"})
	require.NoError(t, err)
	check, err := env.fit.CreateFitCheck(env.ctx, service.CreateFitCheckParams{ItemID: item.ID})
	require.NoError(t, err)
	require.NoError(t, env.fit.SetItemFit(env.ctx, service.SetItemFitParams{ItemID: item.ID, Level: service.FitWell, SetBy: service.FitSetByYou}))
	guide, err := env.fit.CreateFitGuide(env.ctx, service.FitGuide{Category: "Outerwear", Kind: "link", URL: "https://e.com", Title: "G"})
	require.NoError(t, err)
	_, err = env.fit.ReplaceFitRules(env.ctx, "Outerwear", []service.FitRule{{Name: "A", Rule: "B", GuideID: guide.ID}})
	require.NoError(t, err)

	_, err = env.fit.DeleteFitGuide(env.ctx, guide.ID)
	require.NoError(t, err)
	rules, err := env.fit.ListFitRules(env.ctx, "Outerwear")
	require.NoError(t, err)
	require.Len(t, rules, 1)
	assert.Equal(t, uuid.Nil, rules[0].GuideID)

	require.NoError(t, env.items.DeleteItem(env.ctx, item.ID))
	photos, err := env.fit.ListFitPhotos(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, photos)
	_, err = env.fit.GetFitCheck(env.ctx, check.ID)
	require.ErrorIs(t, err, service.ErrFitCheckNotFound)
	events, err := env.fit.ListFitEvents(env.ctx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, events)
}

type fitStoreEnv struct {
	wearStoreEnv
	fit    *store.FitStore
	userID uuid.UUID
	ctx    context.Context
}

func setupFitStore(t *testing.T) fitStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	userID := createUser(t, pool)
	return fitStoreEnv{
		wearStoreEnv: wearStoreEnv{pool: pool, items: gothreadstest.NewItemService(pool), wear: store.NewWearStore(pool)},
		fit:          store.NewFitStore(pool),
		userID:       userID,
		ctx:          authContext(t.Context(), userID),
	}
}
