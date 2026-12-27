package processors_test

import (
	"context"
	"testing"
	"time"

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
	"gothreads/internal/store/queue"
)

func TestIntegrationTripDraftLifecycle(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner, other := createProcessorUser(t, pool), createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: other, IsAuthenticated: true})
	queries := db.New(pool)
	items := gothreadstest.NewItemService(pool)
	makeItem := func(ctx context.Context, user uuid.UUID, name string) uuid.UUID {
		item, err := items.CreateItem(ctx, user, service.CreateItemInput{Name: name, Category: "Shoes"})
		require.NoError(t, err)
		return item.ID
	}
	kept := makeItem(ctx, owner, "Kept")
	worn := makeItem(ctx, owner, "Worn")
	generated := makeItem(ctx, owner, "Generated")
	deleted := makeItem(ctx, owner, "Deleted")
	foreign := makeItem(otherCtx, other, "Foreign")
	require.NoError(t, items.DeleteItem(ctx, deleted))
	first := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	settings := service.TripSettings{Destination: "Lisbon", Depart: first, Return: first.AddDate(0, 0, 4), Bag: service.TripBagPersonalItem}
	suggestion := ai.TripSuggestion{Notes: "Rewear", Days: []ai.TripSuggestionDay{
		{Date: "2027-06-12", Title: "Replacement", ItemIDs: []string{kept.String(), generated.String(), generated.String()}},
		{Date: "2027-06-13", Title: "Foreign", ItemIDs: []string{generated.String(), foreign.String()}},
		{Date: "2027-06-14", Title: "Deleted", ItemIDs: []string{deleted.String()}},
		{Date: "2027-06-15", Title: "Walk", ItemIDs: []string{kept.String(), generated.String()}},
		{Date: "2027-06-15", Title: "Duplicate", ItemIDs: []string{kept.String()}},
		{Date: "2027-06-20", Title: "Outside", ItemIDs: []string{kept.String()}},
	}}
	calls := 0
	suggest := tripSuggestionFunc(func(_ context.Context, input ai.SuggestTripInput) (ai.TripSuggestion, error) {
		calls++
		if calls == 1 {
			var ids []string
			for _, item := range input.Wardrobe {
				ids = append(ids, item.ID)
			}
			require.ElementsMatch(t, []string{kept.String(), worn.String(), generated.String()}, ids)
			require.Len(t, input.CurrentLooks, 1)
		}
		require.Equal(t, []string{worn.String()}, input.Extras)
		require.Equal(t, "- You pack light", input.Taste)
		return suggestion, nil
	})
	queueStore, err := queue.New(pool)
	require.NoError(t, err)
	taste := mocks.NewMockTastePrompter(t)
	taste.EXPECT().PromptTaste(mock.Anything).Return("- You pack light")
	svc := service.NewTripService(store.NewTripStore(pool)).WithDrafts(store.NewItemUploadStore(queries), processors.NewJobEnqueuer(pool, queueStore), suggest).WithTaste(taste)
	processor := &processors.TripSuggest{Svc: svc}
	trip, err := svc.Create(ctx, owner, settings)
	require.NoError(t, err)
	trip, err = svc.SetLook(ctx, owner, trip.ID, trip.PlanVersion, first, "Manual", []uuid.UUID{kept})
	require.NoError(t, err)
	trip, err = svc.SetExtra(ctx, owner, trip.ID, trip.PlanVersion, worn, true)
	require.NoError(t, err)
	otherSettings := settings
	otherSettings.Depart = settings.Return.AddDate(0, 0, 1)
	otherSettings.Return = otherSettings.Depart
	otherTrip, err := svc.Create(ctx, owner, otherSettings)
	require.NoError(t, err)
	enqueue := func() uuid.UUID { id, err := svc.EnqueueDraft(ctx, owner, trip.ID); require.NoError(t, err); return id }
	process := func(ctx context.Context, id uuid.UUID) error {
		return processor.Process(ctx, mustJSON(t, jobpayloads.TripSuggestJob{JobID: id}))
	}
	job := enqueue()
	require.ErrorIs(t, process(otherCtx, job), service.ErrNotFound)
	crossTrip, err := svc.Create(otherCtx, other, settings)
	require.NoError(t, err)
	crossJob, err := svc.EnqueueDraft(otherCtx, other, crossTrip.ID)
	require.NoError(t, err)
	_, err = svc.GetDraft(ctx, owner, trip.ID, crossJob, false)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = svc.GetDraft(otherCtx, other, trip.ID, job, false)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = svc.ApplyDraft(ctx, owner, otherTrip.ID, job, true)
	require.ErrorIs(t, err, service.ErrNotFound)
	wrongKind := createProcessorJob(t, ctx, queries, owner, service.OutfitSuggestJobKind, "")
	require.ErrorIs(t, process(ctx, wrongKind), service.ErrNotFound)
	_, err = svc.GetDraft(ctx, owner, trip.ID, wrongKind, false)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.NoError(t, process(ctx, job))
	after, err := svc.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, trip, after)
	preview, err := svc.GetDraft(ctx, owner, trip.ID, job, false)
	require.NoError(t, err)
	require.Len(t, preview.Days, 2)
	require.Len(t, preview.Changes, 1)
	require.Equal(t, "Walk", preview.Changes[0].Title)
	require.True(t, preview.Packing.OverShoeCap)
	_, err = svc.SetPacking(ctx, owner, trip.ID, kept, false, true)
	require.NoError(t, err)
	_, err = svc.SetPacking(ctx, owner, trip.ID, worn, true, false)
	require.NoError(t, err)
	preview, err = svc.GetDraft(ctx, owner, trip.ID, job, true)
	require.NoError(t, err)
	require.Len(t, preview.Changes, 2)
	require.Equal(t, 1, preview.Packing.Packed)
	require.Equal(t, 1, preview.Packing.ShoesWorn)
	stale := enqueue()
	require.NoError(t, process(ctx, stale))
	applied, err := svc.ApplyDraft(ctx, owner, trip.ID, job, true)
	require.NoError(t, err)
	require.Equal(t, "Replacement", applied.Days[0].Title)
	require.Len(t, applied.Days[0].ItemIDs, 2)
	require.Equal(t, preview.Packing.Packed, service.BuildPacking(applied).Packed)
	require.Equal(t, preview.Packing.ShoesWorn, service.BuildPacking(applied).ShoesWorn)
	for _, id := range []uuid.UUID{job, stale} {
		_, err = svc.ApplyDraft(ctx, owner, trip.ID, id, true)
		require.ErrorIs(t, err, service.ErrTripConflict)
	}
	job = enqueue()
	suggestion.Days = []ai.TripSuggestionDay{{Date: "2027-06-12", ItemIDs: []string{foreign.String()}}}
	require.Error(t, process(ctx, job))
	require.Equal(t, string(db.JobStatusFailed), fetchProcessorJob(t, ctx, pool, job).Status)
	var maxAttempts int
	require.NoError(t, pool.QueryRow(ctx, `SELECT r.max_attempts FROM river_job r JOIN jobs j ON j.river_job_id = r.id WHERE j.id = $1`, job).Scan(&maxAttempts))
	require.Equal(t, 1, maxAttempts, "River must not rerun a draft whose failure stops polling")
	after, err = svc.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, applied, after)
	suggestion.Days = []ai.TripSuggestionDay{{Date: "2027-06-16", ItemIDs: []string{generated.String()}}}
	stale = enqueue()
	require.NotEqual(t, job, stale, "a manual retry queues a fresh draft")
	require.NoError(t, process(ctx, stale))
	_, err = svc.GetDraft(ctx, owner, trip.ID, stale, false)
	require.NoError(t, err)
	// The deleted item is draft-only and on a date the default mode would skip.
	draftOnly := makeItem(ctx, owner, "Draft only")
	suggestion.Days = []ai.TripSuggestionDay{
		{Date: "2027-06-12", ItemIDs: []string{draftOnly.String()}},
		{Date: "2027-06-16", ItemIDs: []string{generated.String()}},
	}
	deletionJob := enqueue()
	require.NoError(t, process(ctx, deletionJob))
	_, err = svc.GetDraft(ctx, owner, trip.ID, deletionJob, false)
	require.NoError(t, err)
	require.NoError(t, items.DeleteItem(ctx, draftOnly))
	_, err = svc.GetDraft(ctx, owner, trip.ID, deletionJob, false)
	require.ErrorIs(t, err, service.ErrTripConflict)
	_, err = svc.ApplyDraft(ctx, owner, trip.ID, deletionJob, false)
	require.ErrorIs(t, err, service.ErrTripConflict)
	after, err = svc.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, applied, after)
	job = enqueue()
	_, err = svc.SetLook(ctx, owner, trip.ID, after.PlanVersion, first, "New manual look", []uuid.UUID{kept})
	require.NoError(t, err)
	_, err = svc.ApplyDraft(ctx, owner, trip.ID, stale, false)
	require.ErrorIs(t, err, service.ErrTripConflict)
	require.ErrorIs(t, process(ctx, job), service.ErrTripConflict)
	require.NoError(t, svc.Delete(ctx, owner, trip.ID))
	_, err = svc.ApplyDraft(ctx, owner, trip.ID, job, true)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationTripDraftWardrobeChanges(t *testing.T) {
	for _, scenario := range []string{"deleted last look item", "deleted one of two look items", "deleted extra", "already archived", "archived after preview"} {
		t.Run(scenario, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			queries := db.New(pool)
			items := gothreadstest.NewItemService(pool)
			makeItem := func(name string) uuid.UUID {
				item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: name, Category: "Shoes"})
				require.NoError(t, err)
				return item.ID
			}
			manual, extra, proposed, alternative := makeItem("Manual"), makeItem("Extra"), makeItem("Proposed"), makeItem("Alternative")
			first := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
			second := first.AddDate(0, 0, 1)
			var candidates []string
			suggest := tripSuggestionFunc(func(_ context.Context, input ai.SuggestTripInput) (ai.TripSuggestion, error) {
				for _, item := range input.Wardrobe {
					candidates = append(candidates, item.ID)
				}
				return ai.TripSuggestion{Days: []ai.TripSuggestionDay{
					{Date: first.Format(time.DateOnly), ItemIDs: []string{proposed.String()}},
					{Date: second.Format(time.DateOnly), ItemIDs: []string{alternative.String()}},
				}}, nil
			})
			queueStore, err := queue.New(pool)
			require.NoError(t, err)
			svc := service.NewTripService(store.NewTripStore(pool)).WithDrafts(store.NewItemUploadStore(queries), processors.NewJobEnqueuer(pool, queueStore), suggest)
			trip, err := svc.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: first, Return: second, Bag: service.TripBagPersonalItem})
			require.NoError(t, err)
			look := []uuid.UUID{manual}
			if scenario == "deleted one of two look items" {
				look = append(look, alternative)
			}
			trip, err = svc.SetLook(ctx, owner, trip.ID, trip.PlanVersion, first, "Manual", look)
			require.NoError(t, err)
			trip, err = svc.SetExtra(ctx, owner, trip.ID, trip.PlanVersion, extra, true)
			require.NoError(t, err)
			if scenario == "already archived" {
				for _, id := range []uuid.UUID{manual, extra, proposed} {
					_, err := items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: id, Archived: true})
					require.NoError(t, err)
				}
			}
			job, err := svc.EnqueueDraft(ctx, owner, trip.ID)
			require.NoError(t, err)
			processor := &processors.TripSuggest{Svc: svc}
			require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.TripSuggestJob{JobID: job})))
			preview, err := svc.GetDraft(ctx, owner, trip.ID, job, false)
			require.NoError(t, err)
			require.Len(t, preview.Changes, 1)
			require.Equal(t, second, preview.Changes[0].Date)

			switch scenario {
			case "already archived":
				require.Equal(t, []string{alternative.String()}, candidates)
				require.Len(t, preview.Days, 1)
				require.Equal(t, 3, preview.Packing.Shoes)
				applied, err := svc.ApplyDraft(ctx, owner, trip.ID, job, false)
				require.NoError(t, err)
				require.Equal(t, trip.Days[0], applied.Days[0])
				require.Len(t, applied.Days, 2)
				require.Equal(t, 3, service.BuildPacking(applied).Shoes)
				return
			case "archived after preview":
				// Validate even a proposed item on a date fill-empty would skip.
				_, err := items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: proposed, Archived: true})
				require.NoError(t, err)
			case "deleted extra":
				require.NoError(t, items.DeleteItem(ctx, extra))
			default:
				require.NoError(t, items.DeleteItem(ctx, manual))
			}
			beforeApply, err := svc.Get(ctx, owner, trip.ID)
			require.NoError(t, err)
			require.Equal(t, trip.PlanVersion, beforeApply.PlanVersion)
			_, err = svc.ApplyDraft(ctx, owner, trip.ID, job, false)
			require.ErrorIs(t, err, service.ErrTripConflict)
			_, err = svc.GetDraft(ctx, owner, trip.ID, job, false)
			require.ErrorIs(t, err, service.ErrTripConflict)
			afterApply, err := svc.Get(ctx, owner, trip.ID)
			require.NoError(t, err)
			require.Equal(t, beforeApply, afterApply)
		})
	}
}

func TestIntegrationTripDraftMinFit(t *testing.T) {
	tests := []struct {
		name     string
		minimum  service.FitLevel
		wantSent []string
		bagAway  bool
		wantLeft []service.TripLeftOut
	}{
		{name: "leaves out main pieces below the owner's minimum", minimum: service.FitWell, wantSent: []string{"Unrated Tee", "Bag"}, wantLeft: []service.TripLeftOut{{Name: "Tight Jeans", Level: service.FitWearable, Reason: service.TripLeftOutFit}}},
		{name: "any fit sends everything", minimum: service.FitNone, wantSent: []string{"Unrated Tee", "Bag", "Tight Jeans"}},
		{name: "leaves out items at repair on departure", minimum: service.FitNone, bagAway: true, wantSent: []string{"Unrated Tee", "Tight Jeans"}, wantLeft: []service.TripLeftOut{{Name: "Bag", Reason: service.TripLeftOutAway, AtRepair: true}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner, other := createProcessorUser(t, pool), createProcessorUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: other, IsAuthenticated: true})
			queries := db.New(pool)
			items := gothreadstest.NewItemService(pool)
			fits := store.NewFitStore(pool)
			settings := store.NewSettingsStore(queries)
			makeItem := func(name, category string, level service.FitLevel) uuid.UUID {
				item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: name, Category: category})
				require.NoError(t, err)
				if level != service.FitNone {
					require.NoError(t, fits.SetItemFit(ctx, service.SetItemFitParams{ItemID: item.ID, Level: level, SetBy: service.FitSetByYou}))
				}
				return item.ID
			}
			tee := makeItem("Unrated Tee", "Tops", service.FitNone)
			jeans := makeItem("Tight Jeans", "Bottoms", service.FitWearable)
			bag := makeItem("Bag", "Accessories", service.FitDoesntFit)
			if tt.bagAway {
				dropped := time.Now().UTC()
				_, err := store.NewRepairStore(pool).CreateRepair(ctx, service.RepairWrite{ItemID: bag, Kind: "repair", Description: "Strap", DroppedOn: &dropped})
				require.NoError(t, err)
			}
			ids := map[string]uuid.UUID{"Tight Jeans": jeans, "Bag": bag}
			require.NoError(t, settings.SetMinFit(ctx, owner, tt.minimum))
			require.NoError(t, settings.SetMinFit(otherCtx, other, service.FitNone))

			first := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
			var sent []string
			suggest := tripSuggestionFunc(func(_ context.Context, input ai.SuggestTripInput) (ai.TripSuggestion, error) {
				for _, item := range input.Wardrobe {
					sent = append(sent, item.Name)
				}
				return ai.TripSuggestion{Days: []ai.TripSuggestionDay{{Date: first.Format(time.DateOnly), ItemIDs: []string{tee.String()}}}}, nil
			})
			queueStore, err := queue.New(pool)
			require.NoError(t, err)
			svc := service.NewTripService(store.NewTripStore(pool)).
				WithDrafts(store.NewItemUploadStore(queries), processors.NewJobEnqueuer(pool, queueStore), suggest).
				WithMinFit(service.NewSettingsService(settings, nil))
			trip, err := svc.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: first, Return: first, Bag: service.TripBagPersonalItem})
			require.NoError(t, err)
			job, err := svc.EnqueueDraft(ctx, owner, trip.ID)
			require.NoError(t, err)

			require.NoError(t, (&processors.TripSuggest{Svc: svc}).Process(ctx, mustJSON(t, jobpayloads.TripSuggestJob{JobID: job})))
			require.ElementsMatch(t, tt.wantSent, sent)

			preview, err := svc.GetDraft(ctx, owner, trip.ID, job, false)
			require.NoError(t, err)
			for i := range tt.wantLeft {
				tt.wantLeft[i].ItemID = ids[tt.wantLeft[i].Name]
			}
			require.Equal(t, tt.wantLeft, preview.LeftOut)
		})
	}
}

type tripSuggestionFunc func(context.Context, ai.SuggestTripInput) (ai.TripSuggestion, error)

func (f tripSuggestionFunc) SuggestTrip(ctx context.Context, input ai.SuggestTripInput) (ai.TripSuggestion, error) {
	return f(ctx, input)
}
