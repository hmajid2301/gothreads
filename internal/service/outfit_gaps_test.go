package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/service/outfitformula"
)

func TestUnitOutfitGapsRankingLifecycle(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	deps := newGapDeps(t)
	wardrobe := gapWardrobe()
	scope := service.GapScope{UserID: userID}
	jobID := uuid.Must(uuid.NewV7())
	current := wardrobe
	deps.items.EXPECT().ListItems(mock.Anything).RunAndReturn(func(context.Context) ([]service.Item, error) { return current, nil })
	deps.wishlist.EXPECT().ListWants(mock.Anything).Return(nil, nil)

	deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()
	var created service.CreateJobInput
	deps.dispatcher.EXPECT().EnqueueGapRanking(ctx, mock.Anything).RunAndReturn(func(_ context.Context, in service.EnqueueGapRankingInput) (service.JobSnapshot, error) {
		created = in.Job
		return service.JobSnapshot{ID: jobID}, nil
	}).Once()
	require.NoError(t, deps.svc.EnqueueRanking(ctx, scope))

	assert.Equal(t, userID, created.UserID)
	assert.Empty(t, created.ResourceType)
	assert.Equal(t, uuid.Nil, created.ResourceID)
	var payload struct {
		Gaps []struct {
			Key        string `json:"key"`
			NewOutfits int    `json:"new_outfits"`
		} `json:"gaps"`
	}
	require.NoError(t, json.Unmarshal(created.Payload, &payload))
	require.Len(t, payload.Gaps, 10)

	deps.jobs.EXPECT().MarkJobProcessing(ctx, jobID).Return(nil).Once()
	deps.jobs.EXPECT().GetJob(ctx, userID, jobID).Return(service.JobSnapshot{ID: jobID, Payload: created.Payload}, nil).Once()
	deps.ranker.EXPECT().RankGaps(ctx, mock.Anything).RunAndReturn(func(_ context.Context, in ai.RankGapsInput) ([]ai.RankedGap, error) {
		require.Len(t, in.Gaps, 10)
		assert.Contains(t, in.Wardrobe, ai.WardrobeCount{Slot: "tops", Swatch: "White", Formality: "casual", Count: 1})
		last := in.Gaps[9]
		return []ai.RankedGap{{Key: last.Key, Name: "Navy chinos", Reason: "Goes with every top."}, {Key: "dress::formal", Name: "Gown"}}, nil
	}).Once()
	var result []byte
	deps.jobs.EXPECT().MarkJobCompleted(ctx, mock.Anything).RunAndReturn(func(_ context.Context, in service.MarkJobCompletedInput) error {
		assert.Empty(t, in.ResourceType)
		result = in.Result
		return nil
	}).Once()
	require.NoError(t, deps.svc.ProcessRanking(ctx, jobID))

	rankedAt := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	completed := service.JobSnapshot{Status: service.JobStatusCompleted, Result: result, CreatedAt: rankedAt, UpdatedAt: rankedAt}
	deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return([]service.JobSnapshot{completed}, nil)
	fresh, err := deps.svc.Gaps(ctx, scope)
	require.NoError(t, err)

	assert.False(t, fresh.Ranking.Stale)
	assert.Equal(t, &rankedAt, fresh.Ranking.RankedAt)
	assert.Equal(t, payload.Gaps[9].Key, fresh.Gaps[0].Key, "the AI order leads")
	assert.Equal(t, "Navy chinos", fresh.Gaps[0].Name)
	assert.Equal(t, "Goes with every top.", fresh.Gaps[0].Reason)
	assert.Equal(t, payload.Gaps[0].Key, fresh.Gaps[1].Key, "missing keys follow in rule order")

	lead := fresh.Gaps[0]
	deps.wishlist.EXPECT().CreateWant(ctx, mock.MatchedBy(func(in service.CreateWantInput) bool { return in.Name == "Navy chinos" })).
		Return(service.Want{Name: "Navy chinos"}, nil).Once()
	added, err := deps.svc.AddGapToWishlist(ctx, service.AddGapInput{UserID: userID, Key: lead.Key})
	require.NoError(t, err)
	assert.Equal(t, "Navy chinos", added.Want.Name, "a fresh ranking names the lead")

	if len(lead.AlsoIn) > 0 {
		chip := lead.AlsoIn[0]
		deps.wishlist.EXPECT().CreateWant(ctx, mock.MatchedBy(func(in service.CreateWantInput) bool { return in.Swatch == chip })).
			RunAndReturn(func(_ context.Context, in service.CreateWantInput) (service.Want, error) {
				return service.Want{Name: in.Name}, nil
			}).Once()
		added, err = deps.svc.AddGapToWishlist(ctx, service.AddGapInput{UserID: userID, Key: lead.Key, Swatch: chip})
		require.NoError(t, err)
		assert.Equal(t, service.GapName(lead.Slot, chip, lead.Formality), added.Want.Name, "chips always get the generic name")
	}

	current = append(slices.Clone(wardrobe), service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Black trousers", Category: "Bottoms", ColorSwatch: "Black", Formality: "casual"})
	stale, err := deps.svc.Gaps(ctx, scope)
	require.NoError(t, err)

	assert.True(t, stale.Ranking.Stale)
	assert.Equal(t, &rankedAt, stale.Ranking.RankedAt)
	i := slices.IndexFunc(stale.Gaps, func(g service.Gap) bool { return g.Key == lead.Key })
	if i >= 0 {
		assert.Equal(t, "Navy chinos", stale.Gaps[i].Name, "names are reused for keys present in both")
	}
}

func TestUnitOutfitGapsRankingState(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	collection := uuid.Must(uuid.NewV7())
	tests := []struct {
		name string
		jobs []service.JobSnapshot
		want service.GapRankingState
	}{
		{name: "never ranked"},
		{name: "queued is running", jobs: []service.JobSnapshot{{Status: service.JobStatusQueued, CreatedAt: now.Add(-time.Minute)}}, want: service.GapRankingState{Running: true}},
		{name: "stuck job failed", jobs: []service.JobSnapshot{{Status: service.JobStatusProcessing, CreatedAt: now.Add(-time.Hour)}}, want: service.GapRankingState{Failed: "AI couldn't rank these right now. Try again in a moment."}},
		{name: "failed shows its message", jobs: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "AI is down", CreatedAt: now}}, want: service.GapRankingState{Failed: "AI is down"}},
		{
			name: "collection jobs belong to another scope",
			jobs: []service.JobSnapshot{{Status: service.JobStatusQueued, CreatedAt: now, HasResource: true, ResourceType: "collection", ResourceID: collection}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			userID := uuid.Must(uuid.NewV7())
			deps := newGapDepsAt(t, now)
			deps.items.EXPECT().ListItems(ctx).Return(gapWardrobe(), nil).Once()
			deps.wishlist.EXPECT().ListWants(ctx).Return(nil, nil).Once()
			deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(tt.jobs, nil).Once()

			got, err := deps.svc.Gaps(ctx, service.GapScope{UserID: userID})
			require.NoError(t, err)

			assert.Equal(t, tt.want, got.Ranking)
			assert.NotEmpty(t, got.Gaps)
		})
	}
}

func TestUnitOutfitGapsEnqueueSkipsWhileRunning(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	userID := uuid.Must(uuid.NewV7())
	now := time.Now()
	deps := newGapDepsAt(t, now)
	deps.items.EXPECT().ListItems(ctx).Return(gapWardrobe(), nil).Once()
	deps.wishlist.EXPECT().ListWants(ctx).Return(nil, nil).Once()
	deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).
		Return([]service.JobSnapshot{{Status: service.JobStatusQueued, CreatedAt: now}}, nil).Once()

	require.NoError(t, deps.svc.EnqueueRanking(ctx, service.GapScope{UserID: userID}))
}

func TestUnitOutfitGapsMarksWanted(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	userID := uuid.Must(uuid.NewV7())
	deps := newGapDeps(t)
	deps.items.EXPECT().ListItems(ctx).Return(gapWardrobe(), nil).Once()
	deps.wishlist.EXPECT().ListWants(ctx).Return([]service.Want{{Category: "Shoes", Formality: "smart_casual"}}, nil).Once()
	deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()

	got, err := deps.svc.Gaps(ctx, service.GapScope{UserID: userID})
	require.NoError(t, err)

	i := slices.IndexFunc(got.Gaps, func(g service.Gap) bool { return g.Key == "shoes::smart_casual" })
	require.GreaterOrEqual(t, i, 0)
	assert.True(t, got.Gaps[i].Wanted)
}

func TestUnitOutfitGapsPairsWith(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	userID := uuid.Must(uuid.NewV7())
	tee := func(n, wears int) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Tee %d", n), Category: "Tops", ColorSwatch: "White", Formality: "casual", WearCount: wears}
	}
	tees := []service.Item{tee(1, 1), tee(2, 2), tee(3, 3), tee(4, 4), tee(5, 5)}
	trainers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual", WearCount: 3}
	deps := newGapDeps(t)
	deps.items.EXPECT().ListItems(ctx).Return(append(slices.Clone(tees), trainers), nil).Once()
	deps.wishlist.EXPECT().ListWants(ctx).Return(nil, nil).Once()
	deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()

	got, err := deps.svc.Gaps(ctx, service.GapScope{UserID: userID})
	require.NoError(t, err)

	require.NotEmpty(t, got.Gaps)
	want := []uuid.UUID{tees[4].ID, tees[3].ID, tees[2].ID, trainers.ID, tees[1].ID, tees[0].ID}
	for _, gap := range got.Gaps {
		assert.Equal(t, want, gap.PairsWith, "most worn first, ties by name: %s", gap.Key)
	}
	assert.Equal(t, map[uuid.UUID]service.Item{
		tees[4].ID: tees[4], tees[3].ID: tees[3], tees[2].ID: tees[2], trainers.ID: trainers,
	}, got.Owned, "only the shown thumbnails are kept")
}

func TestUnitOutfitGapsCollectionScope(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	collection := uuid.Must(uuid.NewV7())
	members := gapWardrobe()[:4]

	tests := []struct {
		name    string
		members []service.Item
		err     error
		wantErr error
	}{
		{name: "counts only members", members: members},
		{name: "another user's collection", err: service.ErrCollectionNotFound, wantErr: service.ErrCollectionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newGapDeps(t)
			deps.collections.EXPECT().ActiveMembers(mock.Anything, collection).Return(tt.members, tt.err).Once()
			if tt.wantErr == nil {
				deps.wishlist.EXPECT().ListWants(mock.Anything).Return(nil, nil).Once()
				deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()
			}

			got, err := deps.svc.Gaps(t.Context(), service.GapScope{UserID: userID, CollectionID: &collection})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			want := wholeWardrobeGaps(t, userID, tt.members)
			assert.Equal(t, want, got.Gaps)
			assert.NotEqual(t, wholeWardrobeGaps(t, userID, gapWardrobe()), got.Gaps)
		})
	}
}

func TestUnitWantNewOutfits(t *testing.T) {
	t.Parallel()

	wardrobe := gapWardrobe()
	in := outfitformula.Input{Pieces: service.FormulaPieces(wardrobe, service.FitNone)}
	navyCasual := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "casual"})
	navyAny := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Navy"})
	shoesCasual := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotShoes, Formality: "casual"})
	require.Positive(t, navyCasual)

	tests := []struct {
		name   string
		want   service.Want
		wantOK bool
		wantN  service.WantOutfits
	}{
		{name: "non-core category", want: service.Want{Category: "Outerwear", Formality: "smart"}},
		{name: "no category", want: service.Want{Name: "Navy chinos"}},
		{name: "owned combos are not skipped", want: service.Want{Category: "Bottoms", Swatch: "Navy", Formality: "casual"}, wantOK: true, wantN: service.WantOutfits{NewOutfits: navyCasual}},
		{name: "empty swatch uses the name", want: service.Want{Name: "Midnight chinos", Category: "Bottoms", Formality: "casual"}, wantOK: true, wantN: service.WantOutfits{NewOutfits: navyCasual}},
		{name: "empty formality is an upper bound", want: service.Want{Category: "Bottoms", Swatch: "Navy"}, wantOK: true, wantN: service.WantOutfits{NewOutfits: navyAny, UpperBound: true}},
		{name: "shoes ignore the swatch", want: service.Want{Category: "Shoes", Swatch: "Red", Formality: "casual"}, wantOK: true, wantN: service.WantOutfits{NewOutfits: shoesCasual}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			deps := newGapDeps(t)
			if tt.wantOK {
				deps.items.EXPECT().ListItems(ctx).Return(wardrobe, nil).Once()
			}

			got, ok, err := deps.svc.WantNewOutfits(ctx, tt.want)
			require.NoError(t, err)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantN, got)
		})
	}
}

func TestUnitAddGapToWishlist(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	in := outfitformula.Input{Pieces: service.FormulaPieces(gapWardrobe(), service.FitNone)}
	navyCasual := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "casual"})
	blackCasual := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Black", Formality: "casual"})
	smartShoes := outfitformula.NewCores(in, outfitformula.Piece{Slot: outfitformula.SlotShoes, Formality: "smart_casual"})
	collection := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		zone       string
		in         service.AddGapInput
		members    []service.Item
		membersErr error
		want       service.CreateWantInput
		wantErr    error
	}{
		{
			name: "owned combo uses the whole wardrobe count",
			in:   service.AddGapInput{Key: "bottom:Navy:casual"},
			want: service.CreateWantInput{
				Kind: service.WantStyle, Name: "Navy bottoms · casual", Category: "Bottoms", Swatch: "Navy", Formality: "casual",
				Notes: fmt.Sprintf("+%d outfits (gap, Dec 2026)", navyCasual),
			},
		},
		{
			name: "chip swatch",
			in:   service.AddGapInput{Key: "bottom:Navy:casual", Swatch: "Black"},
			want: service.CreateWantInput{
				Kind: service.WantStyle, Name: "Black bottoms · casual", Category: "Bottoms", Swatch: "Black", Formality: "casual",
				Notes: fmt.Sprintf("+%d outfits (gap, Dec 2026)", blackCasual),
			},
		},
		{
			name: "shoes",
			in:   service.AddGapInput{Key: "shoes::smart_casual"},
			want: service.CreateWantInput{
				Kind: service.WantStyle, Name: "Smart casual shoes", Category: "Shoes", Formality: "smart_casual",
				Notes: fmt.Sprintf("%s (gap, Dec 2026)", service.PlusOutfits(smartShoes)),
			},
		},
		{
			name: "month follows the user's zone",
			zone: "Pacific/Auckland",
			in:   service.AddGapInput{Key: "bottom:Navy:casual"},
			want: service.CreateWantInput{
				Kind: service.WantStyle, Name: "Navy bottoms · casual", Category: "Bottoms", Swatch: "Navy", Formality: "casual",
				Notes: fmt.Sprintf("+%d outfits (gap, Jan 2027)", navyCasual),
			},
		},
		{
			name:    "collection row counts the whole wardrobe",
			in:      service.AddGapInput{Key: "bottom:Navy:casual", CollectionID: &collection},
			members: gapWardrobe()[:2],
			want: service.CreateWantInput{
				Kind: service.WantStyle, Name: "Navy bottoms · casual", Category: "Bottoms", Swatch: "Navy", Formality: "casual",
				Notes: fmt.Sprintf("+%d outfits (gap, Dec 2026)", navyCasual),
			},
		},
		{
			name:       "unknown collection",
			in:         service.AddGapInput{Key: "bottom:Navy:casual", CollectionID: &collection},
			membersErr: service.ErrCollectionNotFound,
			wantErr:    service.ErrCollectionNotFound,
		},
		{name: "malformed key", in: service.AddGapInput{Key: "layer:Navy:casual"}, wantErr: service.ErrInvalidGap},
		{name: "swatch on shoes", in: service.AddGapInput{Key: "shoes::smart", Swatch: "Black"}, wantErr: service.ErrInvalidGap},
		{name: "unknown swatch", in: service.AddGapInput{Key: "top:White:casual", Swatch: "Teal"}, wantErr: service.ErrInvalidGap},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.zone != "" {
				ctx = clock.WithLocation(ctx, clock.Resolve(tt.zone))
			}
			userID := uuid.Must(uuid.NewV7())
			tt.in.UserID = userID
			deps := newGapDepsAt(t, now)
			if tt.in.CollectionID != nil {
				deps.collections.EXPECT().ActiveMembers(ctx, *tt.in.CollectionID).Return(tt.members, tt.membersErr).Once()
			}
			if tt.wantErr == nil {
				deps.items.EXPECT().ListItems(ctx).Return(gapWardrobe(), nil).Once()
				if tt.in.Swatch == "" {
					deps.jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()
				}
				deps.wishlist.EXPECT().CreateWant(ctx, tt.want).Return(service.Want{Name: tt.want.Name}, nil).Once()
			}

			got, err := deps.svc.AddGapToWishlist(ctx, tt.in)

			require.ErrorIs(t, err, tt.wantErr)
			if tt.wantErr == nil {
				assert.Equal(t, tt.want.Name, got.Want.Name)
			}
		})
	}
}

func BenchmarkGaps(b *testing.B) {
	items := make([]service.Item, 0, 200)
	categories := []string{"Tops", "Tops", "Bottoms", "Shoes", "Dresses", "Outerwear"}
	levels := []string{"casual", "smart_casual", "smart", "formal", ""}
	swatches := []string{"Navy", "White", "Grey", "Black", "Blue", "Green", "Red", "Beige"}
	for i := range 200 {
		items = append(items, service.Item{
			ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Item %d", i), Category: categories[i%len(categories)],
			ColorSwatch: swatches[i%len(swatches)], Formality: levels[i%len(levels)],
		})
	}
	ctx := b.Context()
	userID := uuid.Must(uuid.NewV7())
	lister := mocks.NewMockItemLister(b)
	formula := mocks.NewMockGapFormula(b)
	wishlist := mocks.NewMockGapWishlist(b)
	jobs := mocks.NewMockGapJobStore(b)
	lister.EXPECT().ListItems(ctx).Return(items, nil)
	formula.EXPECT().Prepare(ctx, mock.Anything).RunAndReturn(prepareGaps)
	wishlist.EXPECT().ListWants(ctx).Return(nil, nil)
	jobs.EXPECT().ListRecentJobsByKind(ctx, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil)
	svc := service.NewOutfitGapsService(service.OutfitGapsServiceInput{Items: lister, Formula: formula, Wishlist: wishlist, Jobs: jobs})

	b.ResetTimer()
	for b.Loop() {
		if _, err := svc.Gaps(ctx, service.GapScope{UserID: userID}); err != nil {
			b.Fatal(err)
		}
	}
}

type gapDeps struct {
	svc         *service.OutfitGapsService
	items       *mocks.MockItemLister
	collections *mocks.MockGapCollections
	wishlist    *mocks.MockGapWishlist
	ranker      *mocks.MockGapRanker
	jobs        *mocks.MockGapJobStore
	dispatcher  *mocks.MockGapRankingDispatcher
}

func newGapDeps(t *testing.T) gapDeps {
	return newGapDepsAt(t, time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
}

func newGapDepsAt(t *testing.T, now time.Time) gapDeps {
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
		Items: d.items, Collections: d.collections, Formula: formula, Wishlist: d.wishlist, Ranker: d.ranker, Jobs: d.jobs, Dispatcher: d.dispatcher,
		Now: func() time.Time { return now },
	})
	return d
}

func wholeWardrobeGaps(t *testing.T, userID uuid.UUID, items []service.Item) []service.Gap {
	t.Helper()

	deps := newGapDeps(t)
	deps.items.EXPECT().ListItems(mock.Anything).Return(items, nil).Once()
	deps.wishlist.EXPECT().ListWants(mock.Anything).Return(nil, nil).Once()
	deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitGapsRankJobKind, int32(20)).Return(nil, nil).Once()
	got, err := deps.svc.Gaps(t.Context(), service.GapScope{UserID: userID})
	require.NoError(t, err)
	return got.Gaps
}

func prepareGaps(_ context.Context, items []service.Item) (outfitformula.Input, error) {
	return outfitformula.Input{Pieces: service.FormulaPieces(items, service.FitNone)}, nil
}

func gapWardrobe() []service.Item {
	return []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Grey sweatshirt", Category: "Tops", ColorSwatch: "Grey", Formality: "casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Navy jeans", Category: "Bottoms", ColorSwatch: "Navy", Formality: "casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "White trainers", Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Blue oxford", Category: "Tops", ColorSwatch: "Blue", Formality: "smart_casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "White shirt", Category: "Tops", ColorSwatch: "White", Formality: "smart"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Stone chinos", Category: "Bottoms", ColorSwatch: "Beige", Formality: "smart_casual"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Brown loafers", Category: "Shoes", ColorSwatch: "Brown", Formality: "smart"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Black slip dress", Category: "Dresses", ColorSwatch: "Black", Formality: "formal"},
	}
}
