package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
)

func TestUnitFitJobs_StartCheck(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Category: "Outerwear"}

	tests := []struct {
		name        string
		photos      []service.FitPhoto
		dispatchErr error
		wantErr     error
		wantCheckID bool
	}{
		{name: "no photos", wantErr: service.ErrFitPhotosRequired},
		{name: "creates the check with the job and a rule snapshot", photos: []service.FitPhoto{{Pose: service.FitPoseFront}}},
		{name: "dispatch failure returns no check", photos: []service.FitPhoto{{Pose: service.FitPoseFront}}, dispatchErr: assert.AnError, wantErr: assert.AnError},
		{
			name: "unknown commit still returns the check id", photos: []service.FitPhoto{{Pose: service.FitPoseFront}},
			dispatchErr: service.ErrJobDispatchCommitUnknown, wantErr: service.ErrJobDispatchCommitUnknown, wantCheckID: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			d.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			d.store.EXPECT().ListFitPhotos(mock.Anything, itemID).Return(tt.photos, nil)
			var sentCheckID uuid.UUID
			if tt.photos != nil {
				d.store.EXPECT().ListFitRules(mock.Anything, "Outerwear").Return(nil, nil)
				d.dispatcher.EXPECT().EnqueueItemFit(mock.Anything, mock.MatchedBy(func(in service.EnqueueItemFitInput) bool {
					sentCheckID = in.CheckID
					return in.Job.UserID == userID && in.Job.Label == "Fit check" && in.CheckID != uuid.Nil && in.ItemID == itemID && len(in.Rules) == 5
				})).RunAndReturn(func(_ context.Context, in service.EnqueueItemFitInput) (service.FitCheck, error) {
					if tt.dispatchErr != nil {
						return service.FitCheck{}, tt.dispatchErr
					}
					return service.FitCheck{ID: in.CheckID, ItemID: itemID, JobID: jobID, Status: "pending"}, nil
				})
			}

			check, err := d.svc.StartCheck(t.Context(), userID, itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				if tt.wantCheckID {
					assert.Equal(t, sentCheckID, check.ID)
				} else {
					assert.Equal(t, uuid.Nil, check.ID)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "pending", check.Status)
			assert.Equal(t, sentCheckID, check.ID)
		})
	}
}

func TestUnitFitJobs_ProcessItemFit(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	checkID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}}}
	rules := []service.FitRule{{Name: "Room to layer", Rule: "Over a hoodie"}}
	pending := service.FitCheck{ID: checkID, ItemID: itemID, Status: "pending", Rules: rules}
	photos := make([]service.FitPhoto, 0, len(service.FitPoses))
	wantPhotos := make([]ai.FitPhotoInput, 0, len(service.FitPoses))
	for _, pose := range service.FitPoses {
		photos = append(photos, service.FitPhoto{Pose: pose, ImageKey: fmt.Sprintf("k/%s.png", pose)})
		wantPhotos = append(wantPhotos, ai.FitPhotoInput{Pose: string(pose), Base64: "cG5n", ContentType: "image/png"})
	}
	require.Len(t, wantPhotos, service.AIActions[service.AIItemFit].MaxPhotos)
	x := 0.4

	tests := []struct {
		name        string
		check       service.FitCheck
		checkErr    error
		lookupCause error
		itemErr     error
		aiErr       error
		cancelCause error
		wantErr     bool
	}{
		{name: "deleted check fails without retry", checkErr: service.ErrFitCheckNotFound},
		{name: "interrupted lookup fails the pending check", checkErr: context.Canceled, lookupCause: assert.AnError, wantErr: true},
		{name: "already finished is skipped", check: service.FitCheck{ID: checkID, ItemID: itemID, Status: "done"}},
		{name: "deleted item fails without retry", check: pending, itemErr: service.ErrItemNotFound},
		{name: "ai failure fails the check", check: pending, aiErr: assert.AnError, wantErr: true},
		{name: "remote cancellation leaves the check untouched", check: pending, aiErr: context.Canceled, cancelCause: river.ErrJobCancelledRemotely},
		{name: "shutdown fails the check", check: pending, aiErr: context.Canceled, cancelCause: assert.AnError, wantErr: true},
		{name: "success finishes the check", check: pending},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			liveContext := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil })
			d.store.EXPECT().GetFitCheck(mock.Anything, checkID).RunAndReturn(func(context.Context, uuid.UUID) (service.FitCheck, error) {
				if tt.lookupCause != nil {
					cancel(tt.lookupCause)
				}
				return tt.check, tt.checkErr
			})
			switch {
			case tt.checkErr != nil:
				if tt.lookupCause != nil {
					d.store.EXPECT().FinishFitCheck(liveContext, service.FinishFitCheckParams{ID: checkID, Status: "failed"}).Return(nil)
				}
				d.jobs.EXPECT().MarkJobFailed(liveContext, jobID, fitCheckFailedMessage).Return(service.JobSnapshot{}, nil)
			case tt.check.Status != "pending":
				d.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).Return(nil)
			case tt.itemErr != nil:
				d.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, tt.itemErr)
				d.store.EXPECT().FinishFitCheck(mock.Anything, service.FinishFitCheckParams{ID: checkID, Status: "failed"}).Return(nil)
				d.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, fitCheckFailedMessage).Return(service.JobSnapshot{}, nil)
			default:
				d.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				d.store.EXPECT().ListFitPhotos(mock.Anything, itemID).Return(photos, nil)
				for _, photo := range photos {
					d.images.EXPECT().GetImage(mock.Anything, photo.ImageKey).Return([]byte("png"), "image/png", nil).Once()
				}
				d.store.EXPECT().ListFitGuides(mock.Anything, "Outerwear", itemID).Return([]service.FitGuide{
					{Kind: "link", Title: "Bomber fit", Content: "Room for a knit"},
					{Kind: "photo", Title: "Ref", ImageKey: "k/ref.png"},
				}, nil)
				d.analyzer.EXPECT().CheckFit(mock.Anything, ai.CheckFitInput{
					Category: "Outerwear",
					ItemName: "Rust Bomber Jacket",
					Size:     "M",
					Rules:    []ai.FitRuleInput{{Name: "Room to layer", Rule: "Over a hoodie"}},
					Guides:   []string{"Bomber fit: Room for a knit"},
					Photos:   wantPhotos,
				}).RunAndReturn(func(context.Context, ai.CheckFitInput) (ai.CheckFitResult, error) {
					if tt.cancelCause != nil {
						cancel(tt.cancelCause)
					}
					return ai.CheckFitResult{Level: 2, Verdict: "Too tight", Tip: "Size up", Findings: []ai.FitFindingResult{
						{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: "arms_up", X: &x},
					}}, tt.aiErr
				})
				switch {
				case tt.wantErr:
					d.store.EXPECT().FinishFitCheck(liveContext, service.FinishFitCheckParams{ID: checkID, Status: "failed"}).Return(nil)
					d.jobs.EXPECT().MarkJobFailed(liveContext, jobID, fitCheckFailedMessage).Return(service.JobSnapshot{}, nil)
				case tt.aiErr == nil:
					d.store.EXPECT().FinishFitCheck(mock.Anything, service.FinishFitCheckParams{
						ID: checkID, Status: "done", Level: service.FitBadly, Verdict: "Too tight", Tip: "Size up",
						Findings: []service.FitFinding{{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: service.FitPoseArmsUp, X: &x}},
					}).Return(nil)
				}
			}

			err := d.svc.ProcessItemFitJob(ctx, jobID, checkID)
			assert.Equal(t, tt.wantErr, err != nil, err)
		})
	}
}

func TestUnitFitJobs_RuleSuggestions(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	guideID := uuid.Must(uuid.NewV7())
	guide := service.FitGuide{ID: guideID, Category: "Outerwear", Kind: "link", Title: "Bomber fit", Content: "Length below the hip"}
	suggestions := []ai.FitRuleSuggestion{{Name: "Length", Rule: "Below the hip"}}

	d := newFitDeps(t)
	d.store.EXPECT().GetFitGuide(mock.Anything, guideID).Return(guide, nil)
	d.dispatcher.EXPECT().EnqueueFitRules(mock.Anything, mock.MatchedBy(func(in service.EnqueueFitRulesInput) bool {
		return in.Job.UserID == userID && in.GuideID == guideID && in.Category == "Outerwear"
	})).Return(service.JobSnapshot{ID: jobID}, nil)
	got, err := d.svc.StartRuleSuggestions(t.Context(), userID, guideID)
	require.NoError(t, err)
	assert.Equal(t, jobID, got)

	d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
	d.store.EXPECT().ListFitRules(mock.Anything, "Outerwear").Return(nil, nil)
	d.analyzer.EXPECT().SuggestFitRules(mock.Anything, mock.MatchedBy(func(in ai.SuggestFitRulesInput) bool {
		return in.Category == "Outerwear" && in.Text == "Length below the hip" && len(in.Existing) == 5
	})).Return(suggestions, nil)
	var stored []byte
	d.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
		stored = in.Result
		return in.ID == jobID
	})).Return(nil)
	require.NoError(t, d.svc.ProcessFitRulesJob(t.Context(), service.FitRulesJobInput{JobID: jobID, GuideID: guideID, Category: "Outerwear"}))

	d.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Status: service.JobStatusCompleted, Result: stored}, nil)
	status, list, err := d.svc.RuleSuggestions(t.Context(), userID, jobID)
	require.NoError(t, err)
	assert.Equal(t, service.JobStatusCompleted, status)
	assert.Equal(t, suggestions, list)
	assert.True(t, json.Valid(stored))
}

const fitCheckFailedMessage = "Couldn't check the fit right now. Try again in a moment."

func TestUnitFitSaveCheck(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	checkID := uuid.Must(uuid.NewV7())
	done := service.FitCheck{ID: checkID, ItemID: itemID, Status: "done", Level: service.FitBadly}

	tests := []struct {
		name      string
		level     service.FitLevel
		check     service.FitCheck
		saveErr   error
		wantSetBy service.FitSetBy
		wantErr   error
	}{
		{name: "invalid level", level: 0, check: done, wantErr: service.ErrInvalidFitLevel},
		{name: "same level as ai is by ai", level: service.FitBadly, check: done, wantSetBy: service.FitSetByAI},
		{name: "changed level is by you", level: service.FitWearable, check: done, wantSetBy: service.FitSetByYou},
		{name: "not done", level: service.FitBadly, check: done, wantSetBy: service.FitSetByAI, saveErr: service.ErrFitCheckState, wantErr: service.ErrFitCheckState},
		{name: "unknown commit", level: service.FitBadly, check: done, wantSetBy: service.FitSetByAI, saveErr: service.ErrFitSaveCommitUnknown, wantErr: service.ErrFitSaveCommitUnknown},
		{name: "other item's check", level: service.FitBadly, check: service.FitCheck{ID: checkID, ItemID: uuid.Must(uuid.NewV7()), Status: "done"}, wantErr: service.ErrFitCheckNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			if tt.level.Valid() {
				d.store.EXPECT().GetFitCheck(mock.Anything, checkID).Return(tt.check, nil)
			}
			if tt.wantSetBy != "" {
				d.store.EXPECT().SaveFitCheck(mock.Anything, service.SetItemFitParams{ItemID: itemID, Level: tt.level, SetBy: tt.wantSetBy, CheckID: checkID}).Return(tt.saveErr)
			}
			if tt.wantSetBy != "" && tt.saveErr == nil {
				d.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
			}

			_, err := d.svc.SaveCheck(t.Context(), service.SaveCheckInput{ItemID: itemID, CheckID: checkID, Level: tt.level})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitFitDiscardCheck(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	checkID := uuid.Must(uuid.NewV7())
	d := newFitDeps(t)
	d.store.EXPECT().GetFitCheck(mock.Anything, checkID).Return(service.FitCheck{ID: checkID, ItemID: itemID, Status: "failed"}, nil)
	d.store.EXPECT().MarkFitCheck(mock.Anything, service.MarkFitCheckParams{ID: checkID, From: []string{"done", "failed"}, To: "discarded"}).Return(nil)

	require.NoError(t, d.svc.DiscardCheck(t.Context(), itemID, checkID))
}
