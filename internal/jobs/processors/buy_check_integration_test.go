package processors_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationBuyCheckJob(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	jobStore := appstore.NewItemUploadStore(db.New(pool))
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	sizesStore := appstore.NewSizesStore(pool)
	wishlist := service.NewWishlistService(service.NewWishlistServiceInput{
		Store: appstore.NewWishlistStore(pool), MySizes: sizesStore, Logger: logger,
	})
	items := gothreadstest.NewItemService(pool)
	svc := service.NewBuyCheckService(service.BuyCheckServiceInput{
		Wishlist:   wishlist,
		Chart:      integrationChartFinder{},
		Items:      items,
		Sizes:      service.NewSizesService(service.NewSizesServiceInput{Store: sizesStore, Settings: appstore.NewSettingsStore(db.New(pool))}),
		AI:         integrationPurchaseChecker{},
		Jobs:       jobStore,
		Dispatcher: jobprocessors.NewJobEnqueuer(pool, queue),
	})
	processor := &jobprocessors.BuyCheck{Svc: svc}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jeans, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)
	created, err := wishlist.CreateWant(ctx, service.CreateWantInput{
		Kind: service.WantProduct, Name: "shop.example", URL: "https://shop.example/shirt", Category: "Tops",
	})
	require.NoError(t, err)
	want, err := wishlist.GetWant(ctx, created.ID)
	require.NoError(t, err)

	require.NoError(t, svc.Enqueue(ctx, userID, want.ID))
	require.NoError(t, svc.Enqueue(ctx, userID, want.ID))
	states, err := svc.States(ctx, []service.Want{want})
	require.NoError(t, err)
	require.True(t, states[want.ID].Running)

	var riverJobs []json.RawMessage
	rows, err := pool.Query(t.Context(), `SELECT args FROM river_job`)
	require.NoError(t, err)
	for rows.Next() {
		var args json.RawMessage
		require.NoError(t, rows.Scan(&args))
		riverJobs = append(riverJobs, args)
	}
	require.NoError(t, rows.Err())
	require.Len(t, riverJobs, 1)
	envelope := decodeEnvelope(t, riverJobs[0])
	require.Equal(t, service.BuyCheckJobKind, envelope.Kind)
	payload, err := json.Marshal(envelope.Payload)
	require.NoError(t, err)

	require.NoError(t, processor.Process(ctx, payload))

	states, err = svc.States(ctx, []service.Want{want})
	require.NoError(t, err)
	got := states[want.ID]
	require.False(t, got.Running)
	require.Empty(t, got.Failed)
	require.False(t, got.Stale)
	require.NotNil(t, got.Latest)
	require.Equal(t, service.BuyVerdictBuy, got.Latest.Verdict)
	require.Equal(t, []uuid.UUID{jeans.ID}, got.Latest.PairsWith)

	otherID := createProcessorUser(t, pool)
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: otherID, IsAuthenticated: true})
	other, err := svc.States(otherCtx, []service.Want{want})
	require.NoError(t, err)
	require.Equal(t, service.BuyCheckState{}, other[want.ID])
}

func TestIntegrationJobEnqueuer_EnqueueBuyCheck(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	ctx, input := queueTestJob(t, pool)
	wantID := uuid.Must(uuid.NewV7())
	queued, err := jobprocessors.NewJobEnqueuer(pool, queue).EnqueueBuyCheck(ctx, service.EnqueueBuyCheckInput{Job: input, WantID: wantID})
	require.NoError(t, err)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(1), job.MaxAttempts)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.BuyCheckJobKind, envelope.Kind)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
	require.Equal(t, wantID.String(), envelope.Payload["want_id"])
}

type integrationChartFinder struct{}

func (integrationChartFinder) FindSizeChart(context.Context, string) (service.ProductPage, string, error) {
	return service.ProductPage{Details: service.ProductDetails{Title: "Linen shirt"}}, "S 38in, M 40in", nil
}

type integrationPurchaseChecker struct{}

func (integrationPurchaseChecker) ComparePurchasePhotos(context.Context, ai.PurchasePhotoInput) ([]string, error) {
	return nil, nil
}

func (integrationPurchaseChecker) CheckPurchase(_ context.Context, in ai.PurchaseInput) (ai.PurchaseVerdict, error) {
	ids := make([]string, 0, len(in.Pairable))
	for _, item := range in.Pairable {
		ids = append(ids, item.ID)
	}
	return ai.PurchaseVerdict{Verdict: "buy", Reason: "Pairs well.", PairsWith: ids}, nil
}
