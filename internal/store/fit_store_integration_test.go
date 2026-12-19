package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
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
	defaults := service.DefaultFitRules["Outerwear"]
	outerwear := fitRules("Outerwear", defaults)

	require.NoError(t, env.fit.UpdateFitRule(env.ctx, outerwear(defaults[1].ID), service.FitRule{Name: "Cuffs", Rule: "At the wrist"}))
	list := listFitRules(t, env, "Outerwear")
	require.Len(t, list, len(defaults))
	assert.Equal(t, "Cuffs", list[1].Name)
	assert.NotEqual(t, defaults[1].ID, list[1].ID)
	assertContiguous(t, list, "Outerwear")
	ids := ruleIDs(list)

	require.ErrorIs(t, env.fit.UpdateFitRule(env.ctx, outerwear(defaults[0].ID), service.FitRule{Name: "A", Rule: "B"}), service.ErrFitRuleNotFound)
	require.NoError(t, env.fit.MoveFitRule(env.ctx, outerwear(ids[1]), -1))
	require.NoError(t, env.fit.MoveFitRule(env.ctx, outerwear(ids[1]), -1))
	require.NoError(t, env.fit.DeleteFitRule(env.ctx, outerwear(ids[2])))
	require.NoError(t, env.fit.AddFitRule(env.ctx, outerwear(uuid.Nil), service.FitRule{Name: "Collar", Rule: "Sits flat"}))
	require.ErrorIs(t, env.fit.DeleteFitRule(env.ctx, outerwear(ids[2])), service.ErrFitRuleNotFound)

	list = listFitRules(t, env, "Outerwear")
	assertContiguous(t, list, "Outerwear")
	assert.Equal(t, append([]uuid.UUID{ids[1], ids[0]}, ids[3:]...), ruleIDs(list)[:len(ids)-1])
	assert.Equal(t, "Collar", list[len(list)-1].Name)
	assert.Empty(t, listFitRules(t, env, "Tops"))
}

func TestIntegrationFitStoreRuleLimits(t *testing.T) {
	t.Parallel()

	env := setupFitStore(t)
	tops := fitRules("Tops", nil)
	for range 20 {
		require.NoError(t, env.fit.AddFitRule(env.ctx, tops(uuid.Nil), service.FitRule{Name: "A", Rule: "B"}))
	}
	require.ErrorIs(t, env.fit.AddFitRule(env.ctx, tops(uuid.Nil), service.FitRule{Name: "A", Rule: "B"}), service.ErrInvalidFitRules)
	assert.Len(t, listFitRules(t, env, "Tops"), 20)

	shoes := fitRules("Shoes", nil)
	require.NoError(t, env.fit.AddFitRule(env.ctx, shoes(uuid.Nil), service.FitRule{Name: "Toe", Rule: "Thumb width"}))
	only := listFitRules(t, env, "Shoes")[0].ID
	require.ErrorIs(t, env.fit.DeleteFitRule(env.ctx, shoes(only)), service.ErrInvalidFitRules)
	assert.Len(t, listFitRules(t, env, "Shoes"), 1)
}

func TestIntegrationFitStoreConcurrentRuleEdits(t *testing.T) {
	t.Parallel()

	defaults := service.DefaultFitRules["Outerwear"]
	tests := []struct {
		name    string
		seed    int
		first   func(t *testing.T, ctx context.Context, q *db.Queries, ids []uuid.UUID)
		second  func(ctx context.Context, fit *store.FitStore, ids []uuid.UUID) error
		wantErr error
		want    func(t *testing.T, list []service.FitRule, ids []uuid.UUID)
	}{
		{
			name: "edits to different rules both persist",
			seed: 3,
			first: func(t *testing.T, ctx context.Context, q *db.Queries, ids []uuid.UUID) {
				_, err := q.UpdateFitRule(ctx, db.UpdateFitRuleParams{ID: ids[0], Category: "Outerwear", Name: "First", Rule: "x"})
				require.NoError(t, err)
			},
			second: func(ctx context.Context, fit *store.FitStore, ids []uuid.UUID) error {
				return fit.UpdateFitRule(ctx, fitRules("Outerwear", defaults)(ids[2]), service.FitRule{Name: "Second", Rule: "y"})
			},
			want: func(t *testing.T, list []service.FitRule, ids []uuid.UUID) {
				assert.Equal(t, ids, ruleIDs(list))
				assert.Equal(t, "First", list[0].Name)
				assert.Equal(t, "Second", list[2].Name)
			},
		},
		{
			name: "first edits on defaults seed once",
			first: func(t *testing.T, ctx context.Context, q *db.Queries, _ []uuid.UUID) {
				for i, r := range defaults {
					_, err := q.InsertFitRule(ctx, db.InsertFitRuleParams{Category: "Outerwear", Position: int32(i), Name: r.Name, Rule: r.Rule}) //nolint:gosec // a handful of defaults
					require.NoError(t, err)
				}
			},
			second: func(ctx context.Context, fit *store.FitStore, _ []uuid.UUID) error {
				return fit.UpdateFitRule(ctx, fitRules("Outerwear", defaults)(defaults[0].ID), service.FitRule{Name: "Stale", Rule: "y"})
			},
			wantErr: service.ErrFitRuleNotFound,
			want: func(t *testing.T, list []service.FitRule, _ []uuid.UUID) {
				require.Len(t, list, len(defaults))
				assert.Equal(t, defaults[0].Name, list[0].Name)
			},
		},
		{
			name: "move after a concurrent delete stays contiguous",
			seed: 3,
			first: func(t *testing.T, ctx context.Context, q *db.Queries, ids []uuid.UUID) {
				position, err := q.DeleteFitRule(ctx, db.DeleteFitRuleParams{ID: ids[0], Category: "Outerwear"})
				require.NoError(t, err)
				require.NoError(t, q.CloseFitRuleGap(ctx, db.CloseFitRuleGapParams{Category: "Outerwear", Position: position}))
			},
			second: func(ctx context.Context, fit *store.FitStore, ids []uuid.UUID) error {
				return fit.MoveFitRule(ctx, fitRules("Outerwear", defaults)(ids[2]), -1)
			},
			want: func(t *testing.T, list []service.FitRule, ids []uuid.UUID) {
				assert.Equal(t, []uuid.UUID{ids[2], ids[1]}, ruleIDs(list))
			},
		},
		{
			name: "appends at 19 rules stop at the cap",
			seed: 19,
			first: func(t *testing.T, ctx context.Context, q *db.Queries, _ []uuid.UUID) {
				_, err := q.InsertFitRule(ctx, db.InsertFitRuleParams{Category: "Outerwear", Position: 19, Name: "Twentieth", Rule: "x"})
				require.NoError(t, err)
			},
			second: func(ctx context.Context, fit *store.FitStore, _ []uuid.UUID) error {
				return fit.AddFitRule(ctx, fitRules("Outerwear", defaults)(uuid.Nil), service.FitRule{Name: "Extra", Rule: "y"})
			},
			wantErr: service.ErrInvalidFitRules,
			want: func(t *testing.T, list []service.FitRule, ids []uuid.UUID) {
				require.Len(t, list, 20)
				assert.Equal(t, ids, ruleIDs(list)[:19])
				assert.Equal(t, "Twentieth", list[19].Name)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupFitStore(t)
			ctx, cancel := context.WithTimeout(env.ctx, 8*time.Second)
			defer cancel()
			for i := range tt.seed {
				require.NoError(t, env.fit.AddFitRule(ctx, fitRules("Outerwear", nil)(uuid.Nil), service.FitRule{Name: fmt.Sprintf("Rule %d", i), Rule: "x"}))
			}
			ids := ruleIDs(listFitRules(t, env, "Outerwear"))

			first, err := env.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = first.Rollback(t.Context()) }()
			q := db.New(first)
			require.NoError(t, q.LockFitRules(ctx, "Outerwear"))
			tt.first(t, ctx, q, ids)
			done := make(chan error, 1)
			go func() { done <- tt.second(ctx, env.fit, ids) }()
			waitForWriter(t, ctx, env.pool, first.Conn().PgConn().PID(), done)
			require.NoError(t, first.Commit(ctx))

			err = <-done
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			list := listFitRules(t, env, "Outerwear")
			assertContiguous(t, list, "Outerwear")
			tt.want(t, list, ids)
		})
	}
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
	require.NoError(t, env.fit.AddFitRule(env.ctx, fitRules("Outerwear", nil)(uuid.Nil), service.FitRule{Name: "A", Rule: "B"}))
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
	require.NoError(t, env.fit.AddFitRule(env.ctx, fitRules("Outerwear", nil)(uuid.Nil), service.FitRule{Name: "A", Rule: "B", GuideID: guide.ID}))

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

func fitRules(category string, defaults []service.FitRule) func(uuid.UUID) service.FitRuleMutation {
	return func(id uuid.UUID) service.FitRuleMutation {
		return service.FitRuleMutation{Category: category, ID: id, Defaults: defaults, Max: 20}
	}
}

func listFitRules(t *testing.T, env fitStoreEnv, category string) []service.FitRule {
	t.Helper()

	list, err := env.fit.ListFitRules(env.ctx, category)
	require.NoError(t, err)
	return list
}

func ruleIDs(rules []service.FitRule) []uuid.UUID {
	ids := make([]uuid.UUID, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	return ids
}

func assertContiguous(t *testing.T, rules []service.FitRule, category string) {
	t.Helper()

	for i, r := range rules {
		assert.Equal(t, i, r.Position)
		assert.Equal(t, category, r.Category)
		assert.False(t, r.BuiltIn)
	}
}
