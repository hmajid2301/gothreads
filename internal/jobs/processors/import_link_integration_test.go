package processors_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationJobEnqueuer_EnqueueImportLink(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)
	outfitID := uuid.Must(uuid.NewV7())

	queued, err := enqueuer.EnqueueImportLink(ctx, service.EnqueueImportLinkInput{
		Job: input, SourceURL: "https://shop.example/p/1", OutfitID: &outfitID,
	})
	require.NoError(t, err)
	replacement, err := enqueuer.EnqueueImportLink(ctx, service.EnqueueImportLinkInput{
		Job: input, SourceURL: "https://shop.example/p/1", PageHTML: "<html></html>",
	})
	require.NoError(t, err)
	require.NotEqual(t, queued.RiverJobID, replacement.RiverJobID)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, "default", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.ItemImportLinkJobKind, envelope.Kind)
	require.Equal(t, input.UserID.String(), envelope.UserID)
	require.Equal(t, service.ImportLinkDedupKey(queued.ID, "https://shop.example/p/1"), envelope.DedupKey)
	require.Equal(t, outfitID.String(), envelope.Payload["outfit_id"])
	require.NotContains(t, envelope.Payload, "page_html")

	retry := decodeEnvelope(t, fetchStoredJob(t, ctx, pool, replacement.RiverJobID).Args)
	require.NotEqual(t, envelope.DedupKey, retry.DedupKey)
	require.Equal(t, "<html></html>", retry.Payload["page_html"])
}

func TestIntegrationImportLink_Process(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		page            service.ProductPage
		pageErr         error
		withOutfit      bool
		otherOwner      bool
		published       bool
		legacyItem      bool
		usualSize       bool
		failCommit      bool
		failStatusWrite bool
		wantStatus      string
		wantCategory    string
		wantError       string
		wantCancel      bool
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
			name:         "appends to an outfit published after queueing",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Chinos", Category: "Bottoms"}},
			withOutfit:   true,
			published:    true,
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "Bottoms",
		},
		{
			name:         "reuses an item recorded before atomic completion was deployed",
			pageErr:      service.ErrProductPageUnavailable,
			withOutfit:   true,
			legacyItem:   true,
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "Bottoms",
		},
		{
			name:         "pre-fills usual size under worker identity",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Runner", Brand: "Nike", Category: "Shoes"}},
			usualSize:    true,
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "Shoes",
		},
		{
			name:         "creates draft item without category",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Mystery", Brand: "B", Color: "Red", Description: "D", Materials: []service.Material{{Name: "Wool"}}}},
			wantStatus:   string(db.JobStatusCompleted),
			wantCategory: "",
		},
		{
			name: "completion failure rolls back the item", page: service.ProductPage{Details: service.ProductDetails{Title: "Chinos"}},
			failCommit: true, wantStatus: string(db.JobStatusFailed),
		},
		{
			name:       "fetch failure on the last attempt fails without cancelling",
			pageErr:    service.ErrProductPageUnavailable,
			wantStatus: string(db.JobStatusFailed),
			wantError:  "Couldn't read that page",
		},
		{
			name:       "blocked shop needs help and cancels",
			pageErr:    fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageBlocked),
			wantStatus: string(db.JobStatusNeedsHelp),
			wantError:  "This shop blocks automatic reading. Paste the page source instead.",
			wantCancel: true,
		},
		{
			name:            "failed status write retries before cancelling",
			pageErr:         fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageBlocked),
			failStatusWrite: true,
			wantStatus:      string(db.JobStatusNeedsHelp),
			wantError:       "This shop blocks automatic reading. Paste the page source instead.",
			wantCancel:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			queries := db.New(pool)
			uploads := appstore.NewItemUploadStore(queries)
			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Objects:      appstore.NewUploadObjectStore(pool),
				Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
				Scraper:      fakeScraper{page: tt.page, err: tt.pageErr},
				Extractor:    fakeExtractor{extract: ai.ProductExtract{Formality: "smart_casual", Pattern: "check"}},
				Photos:       newIntegrationMemoryPhotoStorage(),
				Materials:    queries,
				Transactions: appstore.NewItemTransactions(pool),
				Jobs:         uploads,
				Outfits:      appstore.NewOutfitItemAppender(queries),
				MySizes:      appstore.NewSizesStore(pool),
			})
			processor := &jobprocessors.ImportLink{Svc: svc}

			userID := createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			if tt.usualSize {
				_, err := appstore.NewSizesStore(pool).UpsertMySize(ctx, userID, service.MySize{Category: "Shoes", Brand: "Nike", Size: service.Size{System: service.SizeUK, Value: "9"}})
				require.NoError(t, err)
			}
			const sourceURL, batchID = "https://shop.example/p/1", "import-batch"
			queued, err := uploads.CreateJob(ctx, service.CreateJobInput{
				UserID: userID, Kind: service.ItemImportLinkJobKind, Label: sourceURL, Status: service.JobStatusQueued,
				Payload: mustJSON(t, jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: sourceURL, Stage: "queued"}),
			})
			require.NoError(t, err)
			jobID := queued.ID

			var outfitID *uuid.UUID
			outfitOwner, outfitCtx := userID, ctx
			if tt.otherOwner {
				outfitOwner = createProcessorUser(t, pool)
				outfitCtx = identity.SetInContext(t.Context(), identity.User{UserID: outfitOwner, IsAuthenticated: true})
			}
			if tt.withOutfit {
				outfit, err := queries.CreateOutfit(outfitCtx, db.CreateOutfitParams{UserID: outfitOwner, Name: "Draft", IsDraft: true, Tags: []string{}, Seasons: []string{}})
				require.NoError(t, err)
				outfitID = &outfit.ID
				if tt.published {
					_, err := queries.SetOutfitDraft(ctx, db.SetOutfitDraftParams{ID: outfit.ID, IsDraft: false})
					require.NoError(t, err)
				}
			}

			var legacyID uuid.UUID
			if tt.legacyItem {
				params, err := service.ItemInsertParams(userID, service.CreateItemInput{Name: "Chinos", Category: "Bottoms", IsDraft: true})
				require.NoError(t, err)
				item, err := queries.CreateItem(ctx, params)
				require.NoError(t, err)
				legacyID = item.ID
				require.NoError(t, uploads.UpdateJobPayload(ctx, jobID, mustJSON(t, map[string]string{"created_item_id": legacyID.String()})))
			}

			if tt.failCommit {
				_, err := gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `
					CREATE FUNCTION reject_completion() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN
						RAISE check_violation USING MESSAGE = 'rejected completion';
					END;
					$$;
					CREATE CONSTRAINT TRIGGER reject_completion AFTER UPDATE ON jobs
					DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.status = 'completed')
					EXECUTE FUNCTION reject_completion();`)
				require.NoError(t, err)
			}
			args := mustJSON(t, jobpayloads.ImportLinkJob{JobID: jobID, SourceURL: sourceURL, OutfitID: outfitID})
			if tt.failStatusWrite {
				_, err := gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE jobs ADD CONSTRAINT reject_failure CHECK (status::text <> 'needs_help')`)
				require.NoError(t, err)

				err = processor.Process(ctx, args)
				var cancelErr *rivertype.JobCancelError
				require.NotErrorAs(t, err, &cancelErr)
				var dbErr *pgconn.PgError
				require.ErrorAs(t, err, &dbErr)
				require.Equal(t, "reject_failure", dbErr.ConstraintName)
				require.ErrorIs(t, err, service.ErrProductPageBlocked)
				require.Equal(t, string(db.JobStatusProcessing), fetchProcessorJob(t, ctx, pool, jobID).Status)

				_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE jobs DROP CONSTRAINT reject_failure`)
				require.NoError(t, err)
			}
			err = processor.Process(ctx, args)

			snapshot, readErr := uploads.GetJob(ctx, userID, jobID)
			require.NoError(t, readErr)
			state, readErr := jobpayloads.UnmarshalImportLinkState(snapshot.Payload)
			require.NoError(t, readErr)
			require.Equal(t, sourceURL, state.SourceURL)
			require.Equal(t, batchID, state.BatchID)
			job := fetchProcessorJob(t, ctx, pool, jobID)
			if tt.failCommit {
				require.Error(t, err)
				require.NotErrorIs(t, err, service.ErrItemJobCommitUnknown)
				drafts, listErr := queries.ListDraftItems(ctx, 10)
				require.NoError(t, listErr)
				require.Empty(t, drafts)
			}
			require.Equal(t, tt.wantStatus, job.Status)
			if tt.wantError != "" {
				var cancelErr *rivertype.JobCancelError
				require.Equal(t, tt.wantCancel, errors.As(err, &cancelErr))
				uploadsList, listErr := uploads.ListRecentJobsByKinds(ctx, userID, []string{service.ItemImportLinkJobKind}, 1)
				require.NoError(t, listErr)
				require.Equal(t, tt.wantError, uploadsList[0].ErrorMessage)
				return
			}
			if tt.failCommit {
				return
			}
			require.NoError(t, err)
			require.NoError(t, processor.Process(ctx, args))

			drafts, err := queries.ListDraftItems(ctx, 10)
			require.NoError(t, err)
			require.Len(t, drafts, 1)
			require.True(t, drafts[0].IsDraft)
			require.Equal(t, tt.wantCategory, drafts[0].Category)
			if tt.usualSize {
				require.NotNil(t, drafts[0].SizeSystem)
				require.NotNil(t, drafts[0].SizeValue)
				require.Equal(t, "uk", *drafts[0].SizeSystem)
				require.Equal(t, "9", *drafts[0].SizeValue)
			}
			if tt.legacyItem {
				require.Equal(t, legacyID, drafts[0].ID)
			} else {
				require.NotNil(t, drafts[0].Formality)
				require.Equal(t, "smart_casual", *drafts[0].Formality)
				require.NotNil(t, drafts[0].Pattern)
				require.Equal(t, "check", *drafts[0].Pattern)
			}
			require.Equal(t, string(service.ImportStageDone), state.Stage)
			require.Equal(t, drafts[0].ID.String(), state.CreatedItemID)
			require.True(t, state.PhotoMissing)

			if outfitID != nil {
				var count int
				require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM outfit_items WHERE outfit_id = $1`, *outfitID).Scan(&count))
				if tt.otherOwner {
					require.Zero(t, count, "import must only attach to the user's outfits")
					return
				}
				items, err := queries.GetOutfitItems(ctx, *outfitID)
				require.NoError(t, err)
				require.Len(t, items, 1)
				require.Equal(t, drafts[0].ID, items[0].Item.ID)
			}
		})
	}
}

func TestIntegrationImportDispatchRetryAtomic(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx, input := queueTestJob(t, pool)
	q := db.New(pool)
	jobs := appstore.NewItemUploadStore(q)
	transactions := appstore.NewItemTransactions(pool)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	svc := service.NewProductImportService(service.NewProductImportServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Materials:    q,
		Transactions: transactions,
		Jobs:         jobs,
		Dispatcher:   jobprocessors.NewJobEnqueuer(pool, queue),
	})

	const source = "https://shop.example/rejected"
	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE river_job ADD CONSTRAINT reject_import CHECK (args->'payload'->>'source_url' <> 'https://shop.example/rejected')`)
	require.NoError(t, err)
	batch, err := svc.QueueImports(ctx, input.UserID, service.QueueImportsInput{Links: []string{
		"https://shop.example/first", source, "https://shop.example/last",
	}})
	require.NoError(t, err)
	require.Len(t, batch, 3)
	require.Equal(t, service.ItemUploadStatusQueued, batch[0].Status)
	require.Equal(t, service.ItemUploadStatusFailed, batch[1].Status)
	require.Equal(t, service.ItemUploadStatusQueued, batch[2].Status)
	originalID := batch[1].ID
	before, err := jobs.GetJob(ctx, input.UserID, originalID)
	require.NoError(t, err)
	_, err = svc.RetryImport(ctx, input.UserID, service.RetryImportInput{JobID: originalID})
	require.Error(t, err)
	unchanged, err := jobs.GetJob(ctx, input.UserID, originalID)
	require.NoError(t, err)
	require.JSONEq(t, string(before.Payload), string(unchanged.Payload))

	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE river_job DROP CONSTRAINT reject_import`)
	require.NoError(t, err)
	type retryResult struct {
		upload service.ItemUpload
		err    error
	}
	results := make(chan retryResult, 2)
	for range 2 {
		go func() {
			upload, err := svc.RetryImport(ctx, input.UserID, service.RetryImportInput{JobID: originalID})
			results <- retryResult{upload: upload, err: err}
		}()
	}
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, service.ErrImportNotRetryable)

	require.NoError(t, jobs.UpdateJobPayload(ctx, originalID, before.Payload))
	require.ErrorIs(t, jobs.MarkJobProcessing(ctx, originalID), service.ErrNotFound)
	_, err = jobs.MarkJobFailed(ctx, originalID, "stale failure")
	require.ErrorIs(t, err, service.ErrNotFound)
	old, err := jobs.GetJob(ctx, input.UserID, originalID)
	require.NoError(t, err)
	state, err := jobpayloads.UnmarshalImportLinkState(old.Payload)
	require.NoError(t, err)
	require.Equal(t, winner.upload.ID.String(), state.RetriedAs)
	result, err := transactions.CompleteItemJob(ctx, service.CompleteItemJobInput{
		JobID: originalID, UserID: input.UserID, Kind: service.ItemImportLinkJobKind,
		Item: service.CreateItemInput{Name: "Stale result", IsDraft: true},
	})
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, result.Item.ID)
	all, err := jobs.ListRecentJobsByKind(ctx, input.UserID, service.ItemImportLinkJobKind, 10)
	require.NoError(t, err)
	require.Len(t, all, 4)
}

type fakeExtractor struct {
	extract ai.ProductExtract
}

func (f fakeExtractor) ExtractProduct(context.Context, string) (ai.ProductExtract, error) {
	return f.extract, nil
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
