package service_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitUploadAndAnalyzeManyForOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		exists       bool
		categoryHint string
		wantErr      error
	}{
		{name: "queues upload bound to the outfit", exists: true},
		{name: "category hint reaches the job", exists: true, categoryHint: "Shoes"},
		{name: "unknown outfit is not found", exists: false, wantErr: service.ErrOutfitNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, _, photos, _, _, jobs := newTestItemService(t)
			outfits := mocks.NewMockOutfitItemAppender(t)
			svc.WithOutfits(outfits)
			outfits.EXPECT().OutfitExists(mock.Anything, outfitID).Return(tt.exists, nil)

			if tt.wantErr == nil {
				photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
				jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(in service.EnqueueAnalyzeUploadInput) bool {
					state, err := jobpayloads.UnmarshalAnalyzeUploadState(in.Job.Payload)
					return err == nil && state.OutfitID == outfitID.String() && in.OutfitID != nil && *in.OutfitID == outfitID && in.CategoryHint == tt.categoryHint
				})).RunAndReturn(func(_ context.Context, in service.EnqueueAnalyzeUploadInput) (service.JobSnapshot, error) {
					return service.JobSnapshot{ID: jobID, Kind: in.Job.Kind, Status: service.JobStatusQueued, Payload: in.Job.Payload}, nil
				})
			}

			result, err := svc.UploadAndAnalyzeMany(t.Context(), userID, service.UploadAndAnalyzeManyInput{
				Files:        []service.UploadFileInput{{Filename: "tee.png", ImageData: testPNG}},
				OutfitID:     &outfitID,
				CategoryHint: tt.categoryHint,
			})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, result.Uploads, 1)
			require.NotNil(t, result.Uploads[0].OutfitID)
			assert.Equal(t, outfitID, *result.Uploads[0].OutfitID)
		})
	}
}

func TestUnitProcessAnalyzeUploadAppendsToOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		outfitID     *uuid.UUID
		appendErr    error
		analysed     string
		categoryHint string
		wantCategory string
	}{
		{name: "no outfit does not append", analysed: "Tops", wantCategory: "Tops"},
		{name: "outfit appends created item", outfitID: &outfitID, analysed: "Tops", wantCategory: "Tops"},
		{name: "append failure still completes the job", outfitID: &outfitID, appendErr: assert.AnError, analysed: "Tops", wantCategory: "Tops"},
		{name: "unknown category uses the chosen row", outfitID: &outfitID, categoryHint: "Shoes", wantCategory: "Shoes"},
		{name: "analysed category beats the chosen row", outfitID: &outfitID, analysed: "Tops", categoryHint: "Shoes", wantCategory: "Tops"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			svc, store, uploads, photos, rembg, analyzer, _ := newTestItemService(t)
			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID, Status: service.JobStatusQueued}, nil)
			uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
			analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Tee", Category: tt.analysed}, nil)
			rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
			photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
			store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.MatchedBy(func(in service.CompleteItemJobInput) bool {
				return in.JobID == jobID && in.UserID == userID && in.OutfitID == tt.outfitID && in.Item.Name == "Tee" && in.Item.Category == tt.wantCategory
			})).Return(service.CompleteItemJobResult{Item: service.Item{ID: itemID, Name: "Tee", Category: "Tops"}, AttachmentErr: tt.appendErr}, nil)
			store.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).Return(nil)

			result, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
				JobID: jobID, SourceImageKey: "items/source.png", OutfitID: tt.outfitID, CategoryHint: tt.categoryHint,
			})
			require.NoError(t, err)
			assert.Equal(t, itemID, result.Item.ID)
		})
	}
}

func TestUnitGetItemUpload(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	linkPayload, _ := json.Marshal(jobpayloads.ImportLinkState{SourceURL: "https://shop.test/p", OutfitID: outfitID.String()})

	tests := []struct {
		name     string
		row      service.JobSnapshot
		err      error
		wantErr  error
		wantKind string
	}{
		{name: "link import", row: service.JobSnapshot{ID: jobID, Kind: service.ItemImportLinkJobKind, Payload: linkPayload}, wantKind: service.ItemImportLinkJobKind},
		{name: "other job kind is not found", row: service.JobSnapshot{ID: jobID, Kind: "outfit.suggest"}, wantErr: service.ErrNotFound},
		{name: "missing job", err: service.ErrNotFound, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, uploads, _, _, _, _ := newTestItemService(t)
			uploads.EXPECT().GetItemJob(mock.Anything, userID, jobID).RunAndReturn(func(context.Context, uuid.UUID, uuid.UUID) (service.JobSnapshot, error) {
				return tt.row, tt.err
			})

			got, err := svc.GetItemUpload(t.Context(), userID, jobID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantKind, got.Kind)
			require.NotNil(t, got.OutfitID)
			assert.Equal(t, outfitID, *got.OutfitID)
		})
	}
}
