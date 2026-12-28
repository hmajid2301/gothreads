package visual_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	aimocks "gothreads/internal/service/ai/mocks"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/service/visual"
	"gothreads/internal/service/visual/mocks"
)

var testKey = visual.ModelKey{Model: "embeddinggemma-2:440m", Dims: 2}

func TestUnitServiceDuplicates(t *testing.T) {
	t.Parallel()

	draft := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "New tee", Category: "Tops", ImageURL: "/images/items/u/new.png", IsDraft: true}
	twin := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "Navy Crew Tee", Category: "Tops", ImageURL: "/images/items/u/twin.png"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "Jeans", Category: "Bottoms", ImageURL: "/images/items/u/jeans.png"}

	tests := []struct {
		name        string
		embedding   visual.Embedding
		embedErr    error
		dismissed   []uuid.UUID
		wantPending bool
		wantHits    []string
	}{
		{name: "pending without an embedding queues one", embedErr: service.ErrNotFound, wantPending: true},
		{
			name:        "pending when the embedding is stale",
			embedding:   visual.Embedding{ItemID: draft.ID, Model: testKey.Model, Dims: 2, ImageKey: "/images/items/u/old.png", Vector: []float32{1, 0}},
			wantPending: true,
		},
		{
			name:      "hits when current",
			embedding: visual.Embedding{ItemID: draft.ID, Model: testKey.Model, Dims: 2, ImageKey: draft.ImageURL, Vector: []float32{1, 0}},
			wantHits:  []string{"Navy Crew Tee"},
		},
		{
			name:      "a dismissed pair is never suggested again",
			embedding: visual.Embedding{ItemID: draft.ID, Model: testKey.Model, Dims: 2, ImageKey: draft.ImageURL, Vector: []float32{1, 0}},
			dismissed: []uuid.UUID{twin.ID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			dismissals := mocks.NewMockDismissals(t)
			items := mocks.NewMockItems(t)
			store := mocks.NewMockStore(t)
			items.EXPECT().GetItem(ctx, draft.ID).Return(draft, nil)
			store.EXPECT().GetItemEmbedding(ctx, draft.ID).Return(tt.embedding, tt.embedErr)
			enqueuer := servicemocks.NewMockItemEmbedEnqueuer(t)
			if tt.wantPending {
				enqueuer.EXPECT().EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: draft.UserID, ItemID: draft.ID}).Return(nil)
			} else {
				dismissals.EXPECT().ListDismissedWith(ctx, draft.ID).Return(tt.dismissed, nil)
				items.EXPECT().ListItems(ctx).Return([]service.Item{draft, twin, jeans}, nil)
				store.EXPECT().ListCurrentItemEmbeddings(ctx, testKey).Return(map[uuid.UUID][]float32{
					draft.ID: {1, 0}, twin.ID: {0.96, 0.28}, jeans.ID: {1, 0},
				}, nil)
			}
			svc := newService(t, serviceDeps{items: items, store: store, enqueuer: enqueuer, dismissals: dismissals})

			state, err := svc.Duplicates(ctx, draft.ID)

			require.NoError(t, err)
			require.Equal(t, tt.wantPending, state.Pending)
			var names []string
			for _, h := range state.Hits {
				names = append(names, h.Item.Name)
			}
			require.Equal(t, tt.wantHits, names)
		})
	}
}

func TestUnitServiceDismissDuplicate(t *testing.T) {
	t.Parallel()

	a := service.Item{ID: uuid.Must(uuid.NewV4())}
	b := service.Item{ID: uuid.Must(uuid.NewV4())}

	tests := []struct {
		name    string
		in      visual.DismissInput
		setup   func(*mocks.MockItems, *mocks.MockDismissals)
		wantErr error
	}{
		{
			name: "stores the pair",
			in:   visual.DismissInput{ItemID: a.ID, OtherItemID: b.ID},
			setup: func(items *mocks.MockItems, d *mocks.MockDismissals) {
				items.EXPECT().GetItem(mock.Anything, a.ID).Return(a, nil)
				items.EXPECT().GetItem(mock.Anything, b.ID).Return(b, nil)
				d.EXPECT().DismissDuplicate(mock.Anything, visual.DismissInput{ItemID: a.ID, OtherItemID: b.ID}).Return(nil)
			},
		},
		{
			name: "an item you can't see is not found",
			in:   visual.DismissInput{ItemID: a.ID, OtherItemID: b.ID},
			setup: func(items *mocks.MockItems, _ *mocks.MockDismissals) {
				items.EXPECT().GetItem(mock.Anything, a.ID).Return(a, nil)
				items.EXPECT().GetItem(mock.Anything, b.ID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name:    "an item is never its own duplicate",
			in:      visual.DismissInput{ItemID: a.ID, OtherItemID: a.ID},
			setup:   func(*mocks.MockItems, *mocks.MockDismissals) {},
			wantErr: service.ErrInvalidItem,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := mocks.NewMockItems(t)
			dismissals := mocks.NewMockDismissals(t)
			tt.setup(items, dismissals)
			svc := newService(t, serviceDeps{items: items, dismissals: dismissals})

			err := svc.DismissDuplicate(t.Context(), tt.in)

			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUnitServiceEmbedItem(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV4()), Category: "Tops", ImageURL: "/images/items/u/tee.png"}
	current := visual.Embedding{ItemID: item.ID, Model: testKey.Model, Dims: 2, ImageKey: item.ImageURL, Vector: []float32{1, 0}}

	tests := []struct {
		name       string
		item       service.Item
		existing   visual.Embedding
		existErr   error
		thumbErr   error
		wantSource []byte
		wantErr    bool
	}{
		{name: "skips an item without a cover", item: service.Item{ID: item.ID}},
		{name: "skips a current embedding", item: item, existing: current},
		{name: "embeds the thumbnail", item: item, existErr: service.ErrNotFound, wantSource: []byte("thumb")},
		{name: "falls back to the cover", item: item, existErr: service.ErrNotFound, thumbErr: errors.New("missing"), wantSource: []byte("cover")},
		{name: "re-embeds a stale key", item: item, existing: visual.Embedding{ItemID: item.ID, Model: testKey.Model, Dims: 2, ImageKey: "/images/old.png"}, wantSource: []byte("thumb")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			items := mocks.NewMockItems(t)
			store := mocks.NewMockStore(t)
			photos := mocks.NewMockPhotos(t)
			embedder := aimocks.NewMockEmbedder(t)
			items.EXPECT().GetItem(ctx, item.ID).Return(tt.item, nil)
			if tt.item.ImageURL != "" {
				store.EXPECT().GetItemEmbedding(ctx, item.ID).Return(tt.existing, tt.existErr)
			}
			if tt.wantSource != nil {
				photos.EXPECT().GetImage(ctx, "items/u/tee.png.thumb480").Return([]byte("thumb"), "image/webp", tt.thumbErr)
				if tt.thumbErr != nil {
					photos.EXPECT().GetImage(ctx, "items/u/tee.png").Return([]byte("cover"), "image/png", nil)
				}
				embedder.EXPECT().EmbedImage(ctx, tt.wantSource).Return([]float32{0, 1}, nil)
				store.EXPECT().UpsertItemEmbedding(ctx, visual.Embedding{ItemID: item.ID, Model: testKey.Model, Dims: 2, ImageKey: item.ImageURL, Vector: []float32{0, 1}}).Return(nil)
			}
			svc := newService(t, serviceDeps{items: items, store: store, photos: photos, embedder: embedder})

			err := svc.EmbedItem(ctx, item.ID)

			require.Equal(t, tt.wantErr, err != nil)
		})
	}
}

func TestUnitServiceSearchPhoto(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "Tee", Category: "Tops"}

	tests := []struct {
		name      string
		rembgErr  error
		wantInput []byte
	}{
		{name: "embeds the background-removed photo", wantInput: []byte("clean")},
		{name: "embeds the original when rembg fails", rembgErr: errors.New("down"), wantInput: []byte("raw")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			items := mocks.NewMockItems(t)
			store := mocks.NewMockStore(t)
			embedder := aimocks.NewMockEmbedder(t)
			rembg := servicemocks.NewMockBgRemover(t)
			rembg.EXPECT().RemoveBackground(ctx, []byte("raw")).Return([]byte("clean"), tt.rembgErr)
			embedder.EXPECT().EmbedImage(ctx, tt.wantInput).Return([]float32{1, 0}, nil)
			items.EXPECT().ListItems(ctx).Return([]service.Item{tee}, nil)
			store.EXPECT().ListCurrentItemEmbeddings(ctx, testKey).Return(map[uuid.UUID][]float32{tee.ID: {1, 0}}, nil)
			svc := newService(t, serviceDeps{items: items, store: store, embedder: embedder, rembg: rembg})

			groups, err := svc.SearchPhoto(ctx, []byte("raw"))

			require.NoError(t, err)
			require.Len(t, groups, 1)
			require.Equal(t, tee.ID, groups[0].Hits[0].Item.ID)
		})
	}
}

func TestUnitServiceStylePrefilterFallsBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := mocks.NewMockStore(t)
	store.EXPECT().ListCurrentItemEmbeddings(ctx, testKey).Return(nil, errors.New("db down"))
	svc := newService(t, serviceDeps{store: store})
	candidates := []service.Item{{Name: "a"}, {Name: "b"}}

	got := svc.StylePrefilter(ctx, service.Item{}, candidates)

	require.Equal(t, candidates, got)
}

func TestUnitSweeperRunOnce(t *testing.T) {
	t.Parallel()

	userA, userB := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	itemA, itemB := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())

	tests := []struct {
		name       string
		candidates []visual.SweepCandidate
		enqueueErr error
		wantErr    bool
	}{
		{name: "nothing to do"},
		{name: "dispatches one job per item as its owner", candidates: []visual.SweepCandidate{{ItemID: itemA, UserID: userA}, {ItemID: itemB, UserID: userB}}},
		{name: "reports a failed dispatch", candidates: []visual.SweepCandidate{{ItemID: itemA, UserID: userA}}, enqueueErr: errors.New("queue down"), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			store := mocks.NewMockSweepStore(t)
			enqueuer := servicemocks.NewMockItemEmbedEnqueuer(t)
			store.EXPECT().DeleteOrphanItemEmbeddings(ctx).Return(0, nil)
			store.EXPECT().PruneItemEmbedJobs(ctx).Return(0, nil)
			store.EXPECT().ListItemsNeedingEmbedding(ctx, visual.ListNeedingEmbeddingInput{Key: testKey, Limit: 200}).Return(tt.candidates, nil)
			for _, c := range tt.candidates {
				enqueuer.EXPECT().EnqueueItemEmbed(mock.MatchedBy(func(ctx context.Context) bool {
					return identity.GetFromContext(ctx).UserID == c.UserID
				}), service.EnqueueItemEmbedInput{UserID: c.UserID, ItemID: c.ItemID, Backfill: true}).Return(tt.enqueueErr)
			}
			sweeper := visual.NewSweeper(visual.NewSweeperInput{Store: store, Enqueuer: enqueuer, Logger: slog.New(slog.DiscardHandler), Key: testKey})

			err := sweeper.RunOnce(ctx)

			require.Equal(t, tt.wantErr, err != nil)
		})
	}
}

type serviceDeps struct {
	items      *mocks.MockItems
	store      *mocks.MockStore
	photos     *mocks.MockPhotos
	embedder   *aimocks.MockEmbedder
	rembg      *servicemocks.MockBgRemover
	enqueuer   *servicemocks.MockItemEmbedEnqueuer
	dismissals *mocks.MockDismissals
}

func newService(t *testing.T, deps serviceDeps) *visual.Service {
	t.Helper()
	in := visual.NewServiceInput{Logger: slog.New(slog.DiscardHandler), Key: testKey}
	if deps.items != nil {
		in.Items = deps.items
	}
	if deps.store != nil {
		in.Store = deps.store
	}
	if deps.photos != nil {
		in.Photos = deps.photos
	}
	if deps.embedder != nil {
		in.Embedder = deps.embedder
	}
	if deps.rembg != nil {
		in.BgRemover = deps.rembg
	}
	if deps.enqueuer != nil {
		in.Enqueuer = deps.enqueuer
	}
	if deps.dismissals != nil {
		in.Dismissals = deps.dismissals
	}
	return visual.NewService(in)
}
