package processors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/visual"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

var embedTestKey = visual.ModelKey{Model: "test-embed", Dims: 2}

func TestIntegrationJobEnqueuer_EnqueueItemEmbed(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, queue)
	ctx, input := queueTestJob(t, pool)
	item := createEmbedItem(t, ctx, pool, "Tee", "Tops")

	require.NoError(t, enqueuer.EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: input.UserID, ItemID: item.ID}))
	require.NoError(t, enqueuer.EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: input.UserID, ItemID: item.ID}))

	var riverID int64
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), max(river_job_id) FROM jobs WHERE kind = 'item.embed'`).Scan(&count, &riverID))
	require.Equal(t, 1, count, "a pending embed job is not duplicated")
	job := fetchStoredJob(t, ctx, pool, riverID)
	require.Equal(t, jobprocessors.EmbedQueue, job.Queue)
	require.Equal(t, int16(1), job.MaxAttempts)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.ItemEmbedJobKind, envelope.Kind)
	require.Equal(t, item.ID.String(), envelope.Payload["item_id"])

	uploads, err := service.NewItemService(service.NewItemServiceInput{Uploads: appstore.NewItemUploadStore(db.New(pool))}).ListRecentItemUploads(ctx, input.UserID, 20)
	require.NoError(t, err)
	require.Empty(t, uploads, "item.embed never shows in the upload feed")
}

func TestIntegrationEmbedItemJob_SkipsWhenCurrent(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, queue)
	ctx, input := queueTestJob(t, pool)
	item := createEmbedItem(t, ctx, pool, "Tee", "Tops")
	embedder := &countingEmbedder{vector: []float32{0.6, 0.8}}
	svc := newVisualService(pool, embedder)
	processor := &jobprocessors.EmbedItem{Svc: svc, Jobs: appstore.NewItemUploadStore(db.New(pool))}

	for range 2 {
		require.NoError(t, enqueuer.EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: input.UserID, ItemID: item.ID}))
		require.NoError(t, processor.Process(ctx, latestEmbedPayload(t, ctx, pool)))
	}

	require.Equal(t, int32(1), embedder.calls.Load())
	stored, err := appstore.NewEmbeddingStore(pool).GetItemEmbedding(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, item.ImageURL, stored.ImageKey)
	require.InDeltaSlice(t, []float32{0.6, 0.8}, stored.Vector, 1e-6)
	var completed int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'item.embed' AND status = 'completed'`).Scan(&completed))
	require.Equal(t, 2, completed)
}

func TestIntegrationBuyCheck_UsesEmbeddings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		embedErr error
		want     func(lookAlike, aiPick uuid.UUID) []uuid.UUID
	}{
		{name: "embedding look-alikes replace the vision path", want: func(lookAlike, _ uuid.UUID) []uuid.UUID { return []uuid.UUID{lookAlike} }},
		{name: "falls back when the embedder errors", embedErr: errors.New("ollama down"), want: func(_, aiPick uuid.UUID) []uuid.UUID { return []uuid.UUID{aiPick} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := gothreadstest.NewDB(t)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			queue, err := storequeue.New(pool)
			require.NoError(t, err)
			userID := createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			lookAlike := createEmbedItem(t, ctx, pool, "Linen shirt", "Tops")
			aiPick := createEmbedItem(t, ctx, pool, "Oxford", "Tops")
			embeddings := appstore.NewEmbeddingStore(pool)
			require.NoError(t, embeddings.UpsertItemEmbedding(ctx, visual.Embedding{ItemID: lookAlike.ID, Model: embedTestKey.Model, Dims: 2, ImageKey: lookAlike.ImageURL, Vector: []float32{1, 0}}))
			require.NoError(t, embeddings.UpsertItemEmbedding(ctx, visual.Embedding{ItemID: aiPick.ID, Model: embedTestKey.Model, Dims: 2, ImageKey: aiPick.ImageURL, Vector: []float32{0, 1}}))
			sizesStore := appstore.NewSizesStore(pool)
			wishlist := service.NewWishlistService(service.NewWishlistServiceInput{Store: appstore.NewWishlistStore(pool), MySizes: sizesStore, Logger: logger})
			jobStore := appstore.NewItemUploadStore(db.New(pool))
			svc := service.NewBuyCheckService(service.BuyCheckServiceInput{
				ProductImages: productImageReader{},
				Wishlist:      wishlist,
				Chart:         productChartFinder{},
				Items:         gothreadstest.NewItemService(pool),
				Sizes:         service.NewSizesService(service.NewSizesServiceInput{Store: sizesStore, Settings: appstore.NewSettingsStore(db.New(pool))}),
				AI:            similarPurchaseChecker{similar: aiPick.ID.String()},
				Jobs:          jobStore,
				Dispatcher:    jobprocessors.NewJobEnqueuer(pool, queue),
			}).WithLookAlikes(newVisualService(pool, &countingEmbedder{vector: []float32{1, 0}, err: tt.embedErr}))
			created, err := wishlist.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "shop", URL: "https://shop.example/shirt", Category: "Tops"})
			require.NoError(t, err)
			want, err := wishlist.GetWant(ctx, created.ID)
			require.NoError(t, err)

			require.NoError(t, svc.Enqueue(ctx, userID, want.ID))
			var args []byte
			require.NoError(t, pool.QueryRow(ctx, `SELECT args FROM river_job ORDER BY id DESC LIMIT 1`).Scan(&args))
			payload, err := json.Marshal(decodeEnvelope(t, args).Payload)
			require.NoError(t, err)
			require.NoError(t, (&jobprocessors.BuyCheck{Svc: svc}).Process(ctx, payload))

			states, err := svc.States(ctx, []service.Want{want})
			require.NoError(t, err)
			require.NotNil(t, states[want.ID].Latest)
			require.Equal(t, tt.want(lookAlike.ID, aiPick.ID), states[want.ID].Latest.SimilarTo)
		})
	}
}

func createEmbedItem(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name, category string) service.Item {
	t.Helper()
	userID := identity.GetFromContext(ctx).UserID
	item, err := gothreadstest.NewItemService(pool).CreateItem(ctx, userID, service.CreateItemInput{
		Name: name, Category: category, ImageURL: fmt.Sprintf("/images/items/%s/%s.png", userID, uuid.Must(uuid.NewV7())),
	})
	require.NoError(t, err)
	return item
}

func latestEmbedPayload(t *testing.T, ctx context.Context, pool *pgxpool.Pool) json.RawMessage {
	t.Helper()
	var args []byte
	require.NoError(t, pool.QueryRow(ctx, `SELECT r.args FROM jobs j JOIN river_job r ON r.id = j.river_job_id
		WHERE j.kind = 'item.embed' ORDER BY j.created_at DESC LIMIT 1`).Scan(&args))
	payload, err := json.Marshal(decodeEnvelope(t, args).Payload)
	require.NoError(t, err)
	return payload
}

func newVisualService(pool *pgxpool.Pool, embedder ai.Embedder) *visual.Service {
	return visual.NewService(visual.NewServiceInput{
		Logger: slog.New(slog.DiscardHandler), Embedder: embedder, Store: appstore.NewEmbeddingStore(pool),
		Items: gothreadstest.NewItemService(pool), Photos: fixedPhotos{}, Key: embedTestKey,
	})
}

type countingEmbedder struct {
	vector []float32
	err    error
	calls  atomic.Int32
}

func (e *countingEmbedder) EmbedImage(context.Context, []byte) ([]float32, error) {
	e.calls.Add(1)
	return e.vector, e.err
}

func (e *countingEmbedder) EmbedText(context.Context, string) ([]float32, error) {
	e.calls.Add(1)
	return e.vector, e.err
}

type fixedPhotos struct{}

func (fixedPhotos) GetImage(context.Context, string) ([]byte, string, error) {
	return []byte("cover"), "image/png", nil
}

type productImageReader struct{}

func (productImageReader) FetchImage(context.Context, string) ([]byte, string, error) {
	return []byte("product"), "image/jpeg", nil
}

type productChartFinder struct{}

func (productChartFinder) FindSizeChart(context.Context, string) (service.ProductPage, string, error) {
	return service.ProductPage{Details: service.ProductDetails{Title: "Linen shirt", ImageURLs: []string{"https://shop.example/shirt.jpg"}}}, "", nil
}

type similarPurchaseChecker struct {
	similar string
}

func (similarPurchaseChecker) ComparePurchasePhotos(context.Context, ai.PurchasePhotoInput) ([]string, error) {
	return nil, errors.New("vision unavailable")
}

func (c similarPurchaseChecker) CheckPurchase(context.Context, ai.PurchaseInput) (ai.PurchaseVerdict, error) {
	return ai.PurchaseVerdict{Verdict: "skip", Reason: "You own one.", SimilarTo: []string{c.similar}}, nil
}
