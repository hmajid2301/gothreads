package processors_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationJobEnqueuer_EnqueueImportLink(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(store)
	ctx := testContext(t)
	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	retryJobID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	riverID, err := enqueuer.EnqueueImportLink(ctx, service.EnqueueImportLinkInput{
		UserID: userID, JobID: jobID, SourceURL: "https://shop.example/p/1", OutfitID: &outfitID,
	})
	require.NoError(t, err)
	retryRiverID, err := enqueuer.EnqueueImportLink(ctx, service.EnqueueImportLinkInput{
		UserID: userID, JobID: retryJobID, SourceURL: "https://shop.example/p/1", PageHTML: "<html></html>",
	})
	require.NoError(t, err)
	require.NotEqual(t, riverID, retryRiverID)

	job := fetchStoredJob(t, ctx, pool, riverID)
	require.Equal(t, "default", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.ItemImportLinkJobKind, envelope.Kind)
	require.Equal(t, userID.String(), envelope.UserID)
	require.Equal(t, jobID.String()+":https://shop.example/p/1", envelope.DedupKey)
	require.Equal(t, outfitID.String(), envelope.Payload["outfit_id"])
	require.NotContains(t, envelope.Payload, "page_html")

	retry := decodeEnvelope(t, fetchStoredJob(t, ctx, pool, retryRiverID).Args)
	require.NotEqual(t, envelope.DedupKey, retry.DedupKey)
	require.Equal(t, "<html></html>", retry.Payload["page_html"])
}

func TestIntegrationImportLink_Process(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		page         service.ProductPage
		pageErr      error
		withOutfit   bool
		otherOwner   bool
		wantStatus   string
		wantCategory string
		wantError    string
	}{
		{
			name:         "creates draft item in outfit",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim.", Materials: []service.Material{{Name: "Cotton"}}}},
			withOutfit:   true,
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "Bottoms",
		},
		{
			name:         "does not append to another user's outfit",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Chinos", Category: "Bottoms"}},
			withOutfit:   true,
			otherOwner:   true,
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "Bottoms",
		},
		{
			name:         "creates draft item without category",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Mystery", Brand: "B", Color: "Red", Description: "D", Materials: []service.Material{{Name: "Wool"}}}},
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "",
		},
		{
			name:       "fetch failure cancels with message",
			pageErr:    service.ErrProductPageUnavailable,
			wantStatus: string(db.JobStatusFailed),
			wantError:  "Couldn't read that page",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			queries := db.New(pool)
			itemStore := appstore.NewItemStore(queries)
			uploads := appstore.NewItemUploadStore(queries)
			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
				Scraper: fakeScraper{page: tt.page, err: tt.pageErr},
				Photos:  newIntegrationMemoryPhotoStorage(),
				Items:   itemStore,
				Jobs:    uploads,
				Outfits: appstore.NewOutfitItemAppender(queries),
			})
			processor := &jobprocessors.ImportLink{Svc: svc}

			userID := createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			jobID := createProcessorJob(t, ctx, queries, userID, service.ItemImportLinkJobKind, "https://shop.example/p/1")

			var outfitID *uuid.UUID
			outfitOwner, outfitCtx := userID, ctx
			if tt.otherOwner {
				outfitOwner = createProcessorUser(t, pool)
				outfitCtx = identity.SetInContext(t.Context(), identity.User{UserID: outfitOwner, IsAuthenticated: true})
			}
			if tt.withOutfit {
				outfit, err := appstore.NewOutfitStore(queries).CreateOutfit(outfitCtx, service.CreateOutfitParams{UserID: outfitOwner, Name: "Draft"})
				require.NoError(t, err)
				outfitID = &outfit.ID
			}

			err := processor.Process(ctx, mustJSON(t, jobpayloads.ImportLinkJob{
				JobID: jobID, SourceURL: "https://shop.example/p/1", OutfitID: outfitID,
			}))

			job := fetchProcessorJob(t, ctx, pool, jobID)
			require.Equal(t, tt.wantStatus, job.Status)
			if tt.wantError != "" {
				var cancelErr *rivertype.JobCancelError
				require.ErrorAs(t, err, &cancelErr)
				uploadsList, listErr := uploads.ListRecentJobsByKinds(ctx, userID, []string{service.ItemImportLinkJobKind}, 1)
				require.NoError(t, listErr)
				require.Equal(t, tt.wantError, uploadsList[0].ErrorMessage)
				return
			}
			require.NoError(t, err)

			drafts, err := queries.ListDraftItems(ctx, 10)
			require.NoError(t, err)
			require.Len(t, drafts, 1)
			require.True(t, drafts[0].IsDraft)
			require.Equal(t, tt.wantCategory, drafts[0].Category)

			if outfitID != nil {
				var count int
				require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM outfit_items WHERE outfit_id = $1`, *outfitID).Scan(&count))
				if tt.otherOwner {
					require.Zero(t, count, "import must not touch another user's outfit")
					return
				}
				items, err := appstore.NewOutfitStore(queries).GetOutfitItems(ctx, *outfitID)
				require.NoError(t, err)
				require.Len(t, items, 1)
				require.Equal(t, drafts[0].ID, items[0].ID)
			}
		})
	}
}

type fakeScraper struct {
	page service.ProductPage
	err  error
}

func (f fakeScraper) ScrapePage(context.Context, string) (service.ProductPage, error) {
	return f.page, f.err
}

func (f fakeScraper) ParsePage(string, string) (service.ProductPage, error) {
	return f.page, f.err
}

func (f fakeScraper) FetchImage(context.Context, string) ([]byte, string, error) {
	return nil, "", service.ErrProductPageUnavailable
}
