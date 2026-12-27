package processors_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationCancelRatingKeepsPreviousResult(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	jobs := store.NewItemUploadStore(db.New(pool))
	owner := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	cancel := store.NewAIJobCancellation(pool, queue)
	outfitID := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name    string
		dismiss bool
	}{
		{"previous", false},
		{"dismissed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: service.OutfitRateJobKind, Status: service.JobStatusPending, ResourceType: "outfit", ResourceID: outfitID, Payload: []byte(`{}`)})
			require.NoError(t, err)
			wantStatus := service.JobStatusCompleted
			var wantErr error
			if tc.dismiss {
				require.NoError(t, cancel.CancelAIJob(ctx, service.CancelAIJobInput{ID: job.ID, UserID: owner, ResourceID: outfitID, Kind: service.OutfitRateJobKind}))
				wantStatus, wantErr = service.JobStatusCancelled, service.ErrJobCancelled
			}

			err = jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: job.ID, ResourceID: outfitID, ResourceType: "outfit", Result: []byte(`{"v":1,"score":8,"feedback":"Rated"}`)})
			require.ErrorIs(t, err, wantErr)
			updated, err := jobs.GetJob(ctx, owner, job.ID)
			require.NoError(t, err)
			require.Equal(t, wantStatus, updated.Status)
			visible, err := jobs.ListCompletedOutfitRatings(ctx, owner, outfitID)
			require.NoError(t, err)
			require.Len(t, visible, 1)
			require.Equal(t, tc.dismiss, visible[0].ID != job.ID)
		})
	}
}

func TestIntegrationOutfitRatingState(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	q := db.New(pool)
	jobs := store.NewItemUploadStore(q)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	dispatcher := processors.NewJobEnqueuer(pool, queue)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := service.NewItemService(service.NewItemServiceInput{Objects: store.NewUploadObjectStore(pool), Logger: logger, Queries: q, Transactions: store.NewItemTransactions(pool)})
	svc := service.NewOutfitService(logger, q, items, nil, integrationOutfitRater{}, jobs, dispatcher)
	owner := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	outfit, err := svc.CreateDraft(ctx, owner, service.CreateOutfitInput{ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	in := service.RateOutfitRequest{UserID: owner, OutfitID: outfit.ID, ItemIDs: []uuid.UUID{item.ID}}

	firstID, err := svc.EnqueueRateOutfit(ctx, in)
	require.NoError(t, err)
	queued, err := jobs.GetJob(ctx, owner, firstID)
	require.NoError(t, err)
	require.Equal(t, outfit.ID, queued.ResourceID)
	require.Equal(t, "outfit", queued.ResourceType)
	require.Equal(t, service.JobStatusQueued, queued.Status)

	processor := processors.OutfitRate{Svc: svc}
	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.OutfitRateJob{JobID: firstID})))
	secondID, err := svc.EnqueueRateOutfit(ctx, in)
	require.NoError(t, err)

	for _, status := range []string{service.JobStatusQueued, service.JobStatusFailed} {
		if status == service.JobStatusFailed {
			_, err := jobs.MarkJobFailed(ctx, secondID, "Rerating failed")
			require.NoError(t, err)
		}
		state, err := svc.OutfitRatingState(ctx, owner, outfit.ID)
		require.NoError(t, err)
		require.NotNil(t, state.Attempt)
		require.Equal(t, secondID, state.Attempt.ID)
		require.Equal(t, status, state.Attempt.Status)
		require.NotNil(t, state.Rating)
		require.Equal(t, 8, state.Rating.Score)
		require.Equal(t, "Strong outfit", state.Rating.Feedback)
		require.Equal(t, []string{"Tee"}, state.Rating.Strengths)
		require.Equal(t, []string{"Add accessory"}, state.Rating.Improvements)
		require.Equal(t, []uuid.UUID{item.ID}, state.Rating.ItemIDs)
		require.Zero(t, state.Rating.PhotoCount)
	}

	completed, err := jobs.GetJob(ctx, owner, firstID)
	require.NoError(t, err)
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(completed.Payload, &payload))
	require.Len(t, payload, 1)
	require.Contains(t, payload, "item_ids")

	stranger := createProcessorUser(t, pool)
	strangerCtx := identity.SetInContext(t.Context(), identity.User{UserID: stranger, IsAuthenticated: true})
	_, err = svc.OutfitRatingState(strangerCtx, stranger, outfit.ID)
	require.ErrorIs(t, err, service.ErrOutfitNotFound)
	in.UserID = stranger
	_, err = svc.EnqueueRateOutfit(strangerCtx, in)
	require.ErrorIs(t, err, service.ErrOutfitNotFound)

	activity, err := jobs.ListRecentOutfitRatingActivity(ctx, owner, 10)
	require.NoError(t, err)
	require.Len(t, activity, 1)
	require.Equal(t, outfit.ID, activity[0].OutfitID)
	require.True(t, activity[0].IsDraft)
	require.Equal(t, service.JobStatusFailed, activity[0].Status)

	for _, tc := range []struct {
		jobID  uuid.UUID
		result string
		clock  string
	}{
		{jobID: secondID, result: `{"v":1,"score":5,"feedback":"Finished first"}`, clock: "2026-01-01T10:00:00Z"},
		{jobID: firstID, result: `{"v":1,"score":8,"feedback":"Finished second"}`, clock: "2026-01-01T10:01:00Z"},
	} {
		_, err := pool.Exec(ctx, `UPDATE jobs SET status = 'completed', result = $2::jsonb, updated_at = $3::text::timestamptz WHERE id = $1`, tc.jobID, tc.result, tc.clock)
		require.NoError(t, err)
	}
	in.UserID = owner
	badID, err := svc.EnqueueRateOutfit(ctx, in)
	require.NoError(t, err)
	require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: badID, ResourceType: "outfit", ResourceID: outfit.ID, Result: []byte(`{"v":999}`)}))
	state, err := svc.OutfitRatingState(ctx, owner, outfit.ID)
	require.NoError(t, err)
	require.NotNil(t, state.Rating)
	require.Equal(t, "Finished second", state.Rating.Feedback)

	activity, err = jobs.ListRecentOutfitRatingActivity(strangerCtx, stranger, 10)
	require.NoError(t, err)
	require.Empty(t, activity)

	olderID, err := svc.EnqueueRateOutfit(ctx, in)
	require.NoError(t, err)
	require.NoError(t, jobs.MarkJobProcessing(ctx, olderID))
	older, err := jobs.GetJob(ctx, owner, olderID)
	require.NoError(t, err)
	newerID, err := svc.EnqueueRateOutfit(ctx, in)
	require.NoError(t, err)
	require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: newerID, ResourceType: "outfit", ResourceID: outfit.ID, Result: []byte(`{"v":1,"score":8,"feedback":"Latest good rating"}`)}))

	t.Run("tracks the older running rating after the newest completes", func(t *testing.T) {
		state, err := svc.OutfitRatingState(ctx, owner, outfit.ID)
		require.NoError(t, err)
		require.NotNil(t, state.Attempt)
		require.Equal(t, olderID, state.Attempt.ID)
		require.Equal(t, service.JobStatusProcessing, state.Attempt.Status)
		require.NotNil(t, state.Rating)
		require.Equal(t, "Latest good rating", state.Rating.Feedback)

		activity, err := jobs.ListRecentOutfitRatingActivity(ctx, owner, 10)
		require.NoError(t, err)
		require.Len(t, activity, 1)
		require.Equal(t, service.JobStatusProcessing, activity[0].Status)
	})

	for _, terminal := range []string{"discarded", "cancelled", "completed", "removed"} {
		t.Run(terminal, func(t *testing.T) {
			id, err := svc.EnqueueRateOutfit(ctx, in)
			require.NoError(t, err)
			job, err := jobs.GetJob(ctx, owner, id)
			require.NoError(t, err)
			require.NoError(t, jobs.MarkJobProcessing(ctx, id))
			for _, riverID := range []int64{older.RiverJobID, job.RiverJobID} {
				if terminal == "removed" {
					_, err = pool.Exec(ctx, `DELETE FROM river_job WHERE id = $1`, riverID)
				} else {
					_, err = pool.Exec(ctx, `UPDATE river_job SET state = $2::river_job_state, finalized_at = NOW() WHERE id = $1`, riverID, terminal)
				}
				require.NoError(t, err)
			}

			state, err := svc.OutfitRatingState(ctx, owner, outfit.ID)
			require.NoError(t, err)
			require.NotNil(t, state.Attempt)
			require.Equal(t, id, state.Attempt.ID)
			require.Equal(t, service.JobStatusFailed, state.Attempt.Status)
			require.NotEmpty(t, state.Attempt.ErrorMessage)
			require.NotNil(t, state.Rating)
			require.Equal(t, "Latest good rating", state.Rating.Feedback)

			activity, err := jobs.ListRecentOutfitRatingActivity(ctx, owner, 10)
			require.NoError(t, err)
			require.Len(t, activity, 1)
			require.Equal(t, service.JobStatusFailed, activity[0].Status)
		})
	}

	require.NoError(t, svc.DeleteDraft(ctx, outfit.ID))
	activity, err = jobs.ListRecentOutfitRatingActivity(ctx, owner, 10)
	require.NoError(t, err)
	require.Empty(t, activity)
}

func TestIntegrationOutfitRatingPhotos(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	q := db.New(pool)
	jobs := store.NewItemUploadStore(q)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := service.NewItemService(service.NewItemServiceInput{Objects: store.NewUploadObjectStore(pool), Logger: logger, Queries: q, Transactions: store.NewItemTransactions(pool)})
	images := newIntegrationMemoryPhotoStorage()
	rater := mocks.NewMockOutfitRater(t)
	svc := service.NewOutfitService(logger, q, items, nil, rater, jobs, processors.NewJobEnqueuer(pool, queue)).WithPhotoStorage(images)
	owner := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	coverKey := fmt.Sprintf("items/%s/tee.png", owner)
	png := mustCreateProcessorTestPNG(t)
	require.NoError(t, images.UploadImage(ctx, owner, png, coverKey, "image/png"))
	item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops", ImageURL: fmt.Sprintf("/images/%s", coverKey)})
	require.NoError(t, err)
	missing, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Missing photo", Category: "Shoes", ImageURL: fmt.Sprintf("/images/items/%s/missing.png", owner)})
	require.NoError(t, err)
	stranger := createProcessorUser(t, pool)
	strangerCtx := identity.SetInContext(t.Context(), identity.User{UserID: stranger, IsAuthenticated: true})
	strangerItem, err := items.CreateItem(strangerCtx, stranger, service.CreateItemInput{Name: "Private coat", Category: "Outerwear"})
	require.NoError(t, err)
	outfit, err := svc.CreateDraft(ctx, owner, service.CreateOutfitInput{ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	_, err = svc.CreateOutfitPhoto(ctx, owner, outfit.ID, png)
	require.NoError(t, err)
	_, err = svc.CreateOutfitPhoto(ctx, owner, outfit.ID, png)
	require.NoError(t, err)

	_, err = svc.EnqueueRateOutfit(ctx, service.RateOutfitRequest{UserID: owner, OutfitID: outfit.ID, ItemIDs: []uuid.UUID{strangerItem.ID}})
	require.ErrorIs(t, err, service.ErrItemNotFound)
	job, err := svc.EnqueueRateOutfit(ctx, service.RateOutfitRequest{UserID: owner, OutfitID: outfit.ID, ItemIDs: []uuid.UUID{item.ID, missing.ID, item.ID}})
	require.NoError(t, err)
	rater.EXPECT().RateOutfit(mock.Anything, mock.MatchedBy(func(in ai.RateOutfitInput) bool {
		if len(in.Items) != 2 || len(in.Photos) != 3 || in.Photos[0].ItemRef < 1 || in.Photos[0].ItemRef > 2 {
			return false
		}
		cover := in.Photos[0]
		return in.Items[cover.ItemRef-1].Name == "Tee" && cover.Label == fmt.Sprintf("#%d cover: Tee", cover.ItemRef) && cover.ContentType == "image/jpeg" && cover.Base64 != "" &&
			in.Photos[1].Label == "Outfit photo 1" && in.Photos[2].Label == "Outfit photo 2"
	})).Return(ai.OutfitRating{Score: 0, Feedback: "Try different shoes", Harmony: &ai.RatingHarmony{Score: 6, Scheme: "neutral", Reason: "Calm neutrals"}}, nil).Once()

	processor := processors.OutfitRate{Svc: svc}
	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.OutfitRateJob{JobID: job, ItemIDs: []uuid.UUID{strangerItem.ID}})))

	state, err := svc.OutfitRatingState(ctx, owner, outfit.ID)
	require.NoError(t, err)
	require.NotNil(t, state.Rating)
	require.ElementsMatch(t, []uuid.UUID{item.ID, missing.ID}, state.Rating.ItemIDs)
	require.Equal(t, 3, state.Rating.PhotoCount)
	require.Equal(t, "Try different shoes", state.Rating.Feedback)
	require.Equal(t, &service.OutfitHarmony{Score: 6, Source: service.HarmonySourcePhotos, Scheme: "neutral", Reason: "Calm neutrals"}, state.Rating.Harmony)
}
