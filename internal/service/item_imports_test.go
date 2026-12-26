package service_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/service/mocks"
)

func TestUnitProcessImport(t *testing.T) {
	t.Parallel()

	const sourceURL = "https://shop.example/p/1"
	fullPage := service.ProductPage{
		Details: service.ProductDetails{
			Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy",
			Description: "Slim chinos.", Materials: []service.Material{{Name: "Cotton", Percent: pct(100)}},
			ImageURLs:        []string{"https://cdn.example.com/img.png"},
			CareInstructions: []carelabel.Instruction{{Kind: carelabel.DoNotTumbleDry, Text: "Do not tumble dry"}},
		},
		Text: "Title: Chinos",
	}

	tests := []struct {
		name          string
		pageHTML      string
		withOutfit    bool
		categoryHint  string
		page          service.ProductPage
		pageErr       error
		extract       *ai.ProductExtract
		wantCategory  string
		wantMaterials []service.Material
		wantFormality string
		wantFailure   string
		markFailedErr error
		attempt       *service.JobAttempt
		wantStatus    string
		wantRiverStop error
		wantReason    string
		wantStages    []string
	}{
		{
			name:          "success saves draft item",
			page:          fullPage,
			extract:       &ai.ProductExtract{Formality: "casual"},
			wantCategory:  "Bottoms",
			wantFormality: "casual",
			wantStages:    []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "ai fills category and care instructions",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Tee"}, Text: "Title: Tee"},
			extract:      &ai.ProductExtract{Category: "Tops", CareInstructions: []carelabel.Instruction{{Kind: carelabel.HandWash, Text: "Hand wash cold"}}},
			wantCategory: "Tops",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name: "ai fills incomplete URL materials without overriding retailer percentages",
			page: service.ProductPage{Details: service.ProductDetails{
				Title: "Jacket", Brand: "Shop", Category: "Outerwear", Color: "Navy", Description: "Wool jacket",
				Materials:        []service.Material{{Name: "Wool", Part: "Shell", Percent: pct(80)}, {Name: "Cotton", Part: "Lining"}},
				CareInstructions: []carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat"}},
			}, Text: "Materials evidence:\nShell: 80% Wool, 20% Nylon\nLining: 100% Cotton"},
			extract: &ai.ProductExtract{Materials: []ai.ProductMaterial{
				{Name: "wool", Part: "shell", Percent: pct(81)},
				{Name: "Cotton", Part: "Lining", Percent: pct(100)},
				{Name: "Nylon", Part: "Shell", Percent: pct(20)},
				{Name: "Acetate", Part: "Shell", Percent: pct(10)},
			}},
			wantCategory:  "Outerwear",
			wantMaterials: []service.Material{{Name: "Wool", Part: "Shell", Percent: pct(80)}, {Name: "Cotton", Part: "Lining", Percent: pct(100)}, {Name: "Nylon", Part: "Shell", Percent: pct(20)}},
			wantStages:    []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "empty category saved as draft",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Thing"}, Text: "Title: Thing"},
			extract:      &ai.ProductExtract{},
			wantCategory: "",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "missing category falls back to the chosen row",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Thing"}, Text: "Title: Thing"},
			extract:      &ai.ProductExtract{},
			categoryHint: "Shoes",
			wantCategory: "Shoes",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "page category beats the chosen row",
			page:         fullPage,
			extract:      &ai.ProductExtract{},
			categoryHint: "Shoes",
			wantCategory: "Bottoms",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:        "scraper error",
			pageErr:     service.ErrProductPageUnavailable,
			wantFailure: "Couldn't read that page",
			wantStages:  []string{"fetching"},
		},
		{
			name:          "scraper error remains terminal when guarded failure update finds no job",
			pageErr:       service.ErrProductPageUnavailable,
			wantFailure:   "Couldn't read that page",
			markFailedErr: fmt.Errorf("failed to update obsolete job: %w", service.ErrNotFound),
			wantStages:    []string{"fetching"},
		},
		{
			name:        "scraper error retries while attempts remain",
			pageErr:     service.ErrProductPageUnavailable,
			wantFailure: "Couldn't read that page",
			attempt:     &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:  service.JobStatusRetrying,
			wantStages:  []string{"fetching"},
		},
		{
			name:        "scraper error fails on the last attempt",
			pageErr:     service.ErrProductPageUnavailable,
			wantFailure: "Couldn't read that page",
			attempt:     &service.JobAttempt{Attempt: 3, MaxAttempts: 3},
			wantStatus:  service.JobStatusFailed,
			wantStages:  []string{"fetching"},
		},
		{
			name:          "blocked shop needs help without retrying",
			pageErr:       fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageBlocked),
			wantFailure:   "This shop blocks automatic reading. Paste the page source instead.",
			attempt:       &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:    service.JobStatusNeedsHelp,
			wantRiverStop: service.ErrJobNeedsHelp,
			wantReason:    "blocked",
			wantStages:    []string{"fetching"},
		},
		{
			name:          "missing page fails without retrying",
			pageErr:       fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageNotFound),
			wantFailure:   "Page not found. Check the link is right.",
			attempt:       &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:    service.JobStatusFailed,
			wantRiverStop: service.ErrJobPermanent,
			wantReason:    "not_found",
			wantStages:    []string{"fetching"},
		},
		{
			name:        "slow shop retries while attempts remain",
			pageErr:     fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout),
			wantFailure: "The shop took too long to respond",
			attempt:     &service.JobAttempt{Attempt: 2, MaxAttempts: 3},
			wantStatus:  service.JobStatusRetrying,
			wantReason:  "timeout",
			wantStages:  []string{"fetching"},
		},
		{
			name:          "pasted html parse error",
			pageHTML:      "<html>",
			pageErr:       service.ErrInvalidProductURL,
			wantFailure:   "Couldn't read that page source",
			attempt:       &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:    service.JobStatusFailed,
			wantRiverStop: service.ErrJobPermanent,
			wantStages:    []string{"fetching"},
		},
		{
			name:          "pasted html success",
			pageHTML:      "<html>",
			page:          fullPage,
			extract:       &ai.ProductExtract{Formality: "smart_casual"},
			wantCategory:  "Bottoms",
			wantFormality: "smart_casual",
			wantStages:    []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:          "no details",
			page:          service.ProductPage{Text: "nothing"},
			extract:       &ai.ProductExtract{},
			attempt:       &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:    service.JobStatusFailed,
			wantRiverStop: service.ErrJobPermanent,
			wantFailure:   "No product details found on that page",
			wantReason:    "no_details",
			wantStages:    []string{"fetching", "reading"},
		},
		{
			name:          "no details in pasted html",
			pageHTML:      "<html>",
			page:          service.ProductPage{Text: "nothing"},
			extract:       &ai.ProductExtract{},
			attempt:       &service.JobAttempt{Attempt: 1, MaxAttempts: 3},
			wantStatus:    service.JobStatusFailed,
			wantRiverStop: service.ErrJobPermanent,
			wantFailure:   "No product details found in that page source",
			wantReason:    "no_details",
			wantStages:    []string{"fetching", "reading"},
		},
		{
			name:          "outfit gets new item",
			page:          fullPage,
			extract:       &ai.ProductExtract{Formality: "Smart"},
			withOutfit:    true,
			wantCategory:  "Bottoms",
			wantFormality: "smart",
			wantStages:    []string{"fetching", "reading", "saving_photo"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			batchID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			if tt.attempt != nil {
				ctx = service.ContextWithJobAttempt(ctx, *tt.attempt)
			}
			deps := newImportDeps(t)

			var outfitID *uuid.UUID
			outfitIDString := ""
			if tt.withOutfit {
				id := uuid.Must(uuid.NewV7())
				outfitID = &id
				outfitIDString = id.String()
			}

			deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{
				ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
				Payload: importStatePayload(t, jobpayloads.ImportLinkState{BatchID: batchID.String(), SourceURL: sourceURL, OutfitID: outfitIDString, CategoryHint: tt.categoryHint, Stage: "queued"}),
			}, nil)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)

			var stages []string
			var reasonRecorded string
			deps.jobs.EXPECT().UpdateJobPayload(mock.Anything, jobID, mock.Anything).RunAndReturn(func(_ context.Context, _ uuid.UUID, payload []byte) error {
				var state jobpayloads.ImportLinkState
				require.NoError(t, json.Unmarshal(payload, &state))
				assert.Empty(t, state.BatchID)
				assert.Empty(t, state.SourceURL)
				assert.Empty(t, state.OutfitID)
				assert.Empty(t, state.CreatedItemID)
				if state.FailReason != "" {
					reasonRecorded = state.FailReason
					return nil
				}
				stages = append(stages, state.Stage)
				return nil
			})

			if tt.pageHTML != "" {
				deps.scraper.EXPECT().ParsePage(sourceURL, tt.pageHTML).Return(tt.page, tt.pageErr)
			} else {
				deps.scraper.EXPECT().ScrapePage(mock.Anything, sourceURL).Return(tt.page, tt.pageErr)
			}
			if tt.extract != nil {
				deps.extractor.EXPECT().ExtractProduct(mock.Anything, tt.page.Text).Return(*tt.extract, nil)
			}

			created := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Created", Category: tt.wantCategory, IsDraft: true}
			if tt.wantFailure != "" {
				outcome := service.MarkJobOutcomeInput{ID: jobID, Status: cmp.Or(tt.wantStatus, service.JobStatusFailed), Message: tt.wantFailure}
				if outcome.Status == service.JobStatusRetrying {
					outcome.Message = ""
				}
				if outcome.Status == service.JobStatusFailed && tt.wantReason == "blocked" {
					outcome.Status = service.JobStatusNeedsHelp
				}
				deps.jobs.EXPECT().MarkJobOutcome(mock.Anything, outcome).Return(tt.markFailedErr)
			} else {
				if len(tt.page.Details.ImageURLs) > 0 {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.page.Details.ImageURLs[0]).Return(testPNG, "image/png", nil)
					deps.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).Return(nil)
					deps.photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, "image/png").Return(nil)
				}
				deps.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.MatchedBy(func(in service.CompleteItemJobInput) bool {
					return in.UserID == userID && in.JobID == jobID && in.OutfitID == outfitID && in.Item.IsDraft && in.Item.Category == tt.wantCategory && in.Item.SourceURL == sourceURL && in.Item.Name != ""
				})).RunAndReturn(func(_ context.Context, in service.CompleteItemJobInput) (service.CompleteItemJobResult, error) {
					wantCare := tt.page.Details.CareInstructions
					if tt.extract != nil && len(wantCare) == 0 {
						wantCare = tt.extract.CareInstructions
					}
					assert.Equal(t, wantCare, in.Item.CareInstructions)
					if tt.wantMaterials != nil {
						assert.Equal(t, tt.wantMaterials, in.Item.Materials)
					}
					assert.Equal(t, tt.wantFormality, in.Item.Formality)
					created.ImageURL = in.Item.ImageURL
					return service.CompleteItemJobResult{Item: created}, nil
				})
			}

			got, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{
				JobID: jobID, SourceURL: sourceURL, PageHTML: tt.pageHTML, OutfitID: outfitID,
			})

			assert.Equal(t, tt.wantStages, stages)
			if tt.wantFailure != "" {
				var importErr *service.ImportFailedError
				require.ErrorAs(t, err, &importErr)
				assert.Equal(t, tt.wantFailure, importErr.Message)
				assert.Equal(t, tt.wantReason, reasonRecorded)
				if tt.wantRiverStop != nil {
					assert.ErrorIs(t, err, tt.wantRiverStop)
				} else {
					assert.NotErrorIs(t, err, service.ErrJobPermanent)
					assert.NotErrorIs(t, err, service.ErrJobNeedsHelp)
				}
				return
			}
			require.NoError(t, err)
			assert.True(t, got.IsDraft)
			assert.Equal(t, tt.wantCategory, got.Category)
			assert.Equal(t, created.ID, got.ID)
		})
	}
}

func TestUnitProcessImportPrefillsUsualSize(t *testing.T) {
	t.Parallel()

	const sourceURL = "https://shop.example/p/1"
	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	tests := []struct {
		name     string
		details  service.ProductDetails
		mine     []service.MySize
		mineErr  error
		wantSize *service.Size
	}{
		{
			name:     "brand entry resolves",
			details:  service.ProductDetails{Title: "Runner", Brand: "Nike", Category: "Shoes"},
			mine:     []service.MySize{{Category: "Shoes", Brand: "Nike", Size: uk9}},
			wantSize: &uk9,
		},
		{
			name:    "tops and shirts prefill the letter size",
			details: service.ProductDetails{Title: "Oxford shirt", Category: "Tops"},
			mine: []service.MySize{
				{Category: "Tops", Size: service.Size{System: service.SizeChest, Value: "40"}},
				{Category: "Tops", Size: service.Size{System: service.SizeLetter, Value: "M"}},
			},
			wantSize: &service.Size{System: service.SizeLetter, Value: "M"},
		},
		{
			name:    "listing fails but import completes",
			details: service.ProductDetails{Title: "Runner", Brand: "Nike", Category: "Shoes"},
			mineErr: errors.New("boom"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			lister := mocks.NewMockMySizeLister(t)
			lister.EXPECT().ListMySizes(mock.Anything).Return(tt.mine, tt.mineErr)
			deps := newImportDepsWithSizes(t, lister)

			deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{
				ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
				Payload: importStatePayload(t, jobpayloads.ImportLinkState{SourceURL: sourceURL, Stage: "queued"}),
			}, nil)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.jobs.EXPECT().UpdateJobPayload(mock.Anything, jobID, mock.Anything).Return(nil)
			deps.scraper.EXPECT().ScrapePage(mock.Anything, sourceURL).Return(service.ProductPage{Details: tt.details}, nil)
			deps.extractor.EXPECT().ExtractProduct(mock.Anything, mock.Anything).Return(ai.ProductExtract{}, nil).Maybe()
			deps.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.CompleteItemJobInput) (service.CompleteItemJobResult, error) {
				assert.Equal(t, tt.wantSize, in.Item.Size.Main)
				return service.CompleteItemJobResult{Item: service.Item{ID: uuid.Must(uuid.NewV7())}}, nil
			}).Once()

			_, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{JobID: jobID, SourceURL: sourceURL})
			require.NoError(t, err)
		})
	}
}

func TestUnitProcessImportPassesOptionalPhotoToCompletion(t *testing.T) {
	t.Parallel()

	const sourceURL = "https://shop.example/p/1"
	tests := []struct {
		name      string
		imageURLs []string
		imageErr  error
		want      bool
	}{
		{name: "photo saved", imageURLs: []string{"https://cdn.example.com/a.png"}, want: false},
		{name: "photo download failed", imageURLs: []string{"https://cdn.example.com/a.png"}, imageErr: errors.New("boom"), want: true},
		{name: "page had no photo", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			deps := newImportDeps(t)
			page := service.ProductPage{Details: service.ProductDetails{Title: "Tee", Brand: "B", Category: "Tops", Color: "Red", ImageURLs: tt.imageURLs}}

			deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{
				ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
				Payload: importStatePayload(t, jobpayloads.ImportLinkState{SourceURL: sourceURL, Stage: "queued"}),
			}, nil)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.jobs.EXPECT().UpdateJobPayload(mock.Anything, jobID, mock.Anything).Return(nil).Times(3)
			deps.scraper.EXPECT().ScrapePage(mock.Anything, sourceURL).Return(page, nil)
			deps.extractor.EXPECT().ExtractProduct(mock.Anything, mock.Anything).Return(ai.ProductExtract{}, nil).Maybe()
			if len(tt.imageURLs) > 0 {
				if tt.imageErr != nil {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.imageURLs[0]).Return(nil, "", tt.imageErr)
				} else {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.imageURLs[0]).Return(testPNG, "image/png", nil)
					deps.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).Return(nil)
					deps.photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, "image/png").Return(nil)
				}
			}
			deps.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.CompleteItemJobInput) (service.CompleteItemJobResult, error) {
				assert.Equal(t, tt.want, in.Item.ImageURL == "")
				return service.CompleteItemJobResult{Item: service.Item{ID: uuid.Must(uuid.NewV7()), ImageURL: in.Item.ImageURL}}, nil
			}).Once()

			_, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{JobID: jobID, SourceURL: sourceURL})
			require.NoError(t, err)
		})
	}
}

func TestUnitProcessImportResumesCreatedItem(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name     string
		outfitID *uuid.UUID
	}{
		{name: "finishes without creating another item"},
		{name: "still adds the item to the outfit", outfitID: &outfitID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", IsDraft: true}
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			deps := newImportDeps(t)

			state := jobpayloads.ImportLinkState{SourceURL: "https://shop.example/p/1", Stage: "saving_photo", CreatedItemID: item.ID.String()}
			deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{
				ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusProcessing, Payload: importStatePayload(t, state),
			}, nil)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.MatchedBy(func(in service.CompleteItemJobInput) bool {
				return in.JobID == jobID && in.UserID == userID && in.OutfitID == tt.outfitID && in.Item.Name == ""
			})).Return(service.CompleteItemJobResult{Item: item}, nil)

			got, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{JobID: jobID, SourceURL: state.SourceURL, OutfitID: tt.outfitID})
			require.NoError(t, err)
			assert.Equal(t, item.ID, got.ID)
		})
	}
}

func TestUnitProcessImportSkipsSuperseded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state jobpayloads.ImportLinkState
		job   string
	}{
		{name: "retried job", state: jobpayloads.ImportLinkState{SourceURL: "https://shop.example/p/1", RetriedAs: uuid.Must(uuid.NewV7()).String()}, job: service.JobStatusFailed},
		{name: "completed job", state: jobpayloads.ImportLinkState{SourceURL: "https://shop.example/p/1"}, job: service.JobStatusCompleted},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			deps := newImportDeps(t)

			deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{
				ID: jobID, Kind: service.ItemImportLinkJobKind, Status: tt.job, Payload: importStatePayload(t, tt.state),
			}, nil)

			got, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{JobID: jobID, SourceURL: tt.state.SourceURL})
			require.NoError(t, err)
			assert.Equal(t, uuid.Nil, got.ID)
		})
	}
}

func TestUnitQueueImports(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("https://shop.example/p/%d", i)
	}

	tests := []struct {
		name          string
		links         []string
		outfitID      *uuid.UUID
		categoryHint  string
		outfitMissing bool
		enqueueErr    error
		wantErr       error
		wantURLs      []string
	}{
		{name: "no links", links: nil, wantErr: service.ErrNoLinks},
		{name: "blank links", links: []string{" ", ""}, wantErr: service.ErrNoLinks},
		{name: "too many links", links: tooMany, wantErr: service.ErrTooManyLinks},
		{
			name:     "duplicates collapsed",
			links:    []string{"https://a.example/1", " https://a.example/1 ", "https://b.example/2"},
			wantURLs: []string{"https://a.example/1", "https://b.example/2"},
		},
		{
			name:     "outfit carried through",
			links:    []string{"https://a.example/1"},
			outfitID: &outfitID,
			wantURLs: []string{"https://a.example/1"},
		},
		{
			name:         "category hint stored on the job",
			links:        []string{"https://a.example/1"},
			outfitID:     &outfitID,
			categoryHint: "Shoes",
			wantURLs:     []string{"https://a.example/1"},
		},
		{
			name:          "outfit not owned",
			links:         []string{"https://a.example/1"},
			outfitID:      &outfitID,
			outfitMissing: true,
			wantErr:       service.ErrOutfitNotFound,
		},
		{
			name:       "enqueue failure returns failed upload",
			links:      []string{"https://a.example/1"},
			enqueueErr: errors.New("queue down"),
			wantURLs:   []string{"https://a.example/1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			deps := newImportDeps(t)
			if tt.outfitID != nil {
				deps.outfits.EXPECT().OutfitExists(mock.Anything, *tt.outfitID).Return(!tt.outfitMissing, nil).Once()
			}

			wantOutfit := ""
			if tt.outfitID != nil {
				wantOutfit = tt.outfitID.String()
			}

			var batchIDs []string
			for _, url := range tt.wantURLs {
				jobID := uuid.Must(uuid.NewV7())
				deps.dispatcher.EXPECT().EnqueueImportLink(mock.Anything, mock.MatchedBy(func(in service.EnqueueImportLinkInput) bool {
					var state jobpayloads.ImportLinkState
					return json.Unmarshal(in.Job.Payload, &state) == nil && in.Job.UserID == userID && in.Job.Label == url &&
						in.SourceURL == url && assert.ObjectsAreEqual(in.OutfitID, tt.outfitID) && state.SourceURL == url && state.OutfitID == wantOutfit &&
						state.CategoryHint == tt.categoryHint && state.Stage == string(service.ImportStageQueued)
				})).RunAndReturn(func(_ context.Context, in service.EnqueueImportLinkInput) (service.JobSnapshot, error) {
					var state jobpayloads.ImportLinkState
					require.NoError(t, json.Unmarshal(in.Job.Payload, &state))
					batchIDs = append(batchIDs, state.BatchID)
					return service.JobSnapshot{ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued, Payload: in.Job.Payload}, tt.enqueueErr
				}).Once()
				if tt.enqueueErr != nil {
					deps.jobs.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
						return in.Status == service.JobStatusFailed && in.ErrorMessage == "Couldn't start that import"
					})).RunAndReturn(func(_ context.Context, in service.CreateJobInput) (service.JobSnapshot, error) {
						return service.JobSnapshot{ID: jobID, Kind: in.Kind, Status: in.Status, ErrorMessage: in.ErrorMessage, Payload: in.Payload}, nil
					}).Once()
				}
			}

			got, err := deps.svc.QueueImports(t.Context(), userID, service.QueueImportsInput{Links: tt.links, OutfitID: tt.outfitID, CategoryHint: tt.categoryHint})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, got, len(tt.wantURLs))
			for i, upload := range got {
				assert.Equal(t, tt.wantURLs[i], upload.SourceURL)
				assert.Equal(t, service.ItemImportLinkJobKind, upload.Kind)
				assert.Equal(t, tt.outfitID, upload.OutfitID)
				if tt.enqueueErr != nil {
					assert.Equal(t, service.ItemUploadStatusFailed, upload.Status)
					assert.Equal(t, "Couldn't start that import", upload.ErrorMessage)
					continue
				}
				assert.Equal(t, service.ImportStageQueued, upload.Stage)
			}
			for _, id := range batchIDs {
				assert.Equal(t, batchIDs[0], id, "one batch for all links")
			}
		})
	}
}

func TestUnitRetryImport(t *testing.T) {
	t.Parallel()

	const sourceURL = "https://shop.example/p/1"
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		kind     string
		status   string
		pageHTML string
		outfitID *uuid.UUID
		lostRace bool
		flagged  bool
		wantErr  error
	}{
		{name: "retry fetch", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed},
		{name: "concurrent retry already claimed", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed, lostRace: true, wantErr: service.ErrImportNotRetryable},
		{name: "retry with pasted html", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed, pageHTML: "<html>page</html>", outfitID: &outfitID},
		{name: "not failed", kind: service.ItemImportLinkJobKind, status: service.JobStatusProcessing, wantErr: service.ErrImportNotRetryable},
		{name: "flagged for operator review", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed, flagged: true, wantErr: service.ErrImportNotRetryable},
		{name: "wrong kind", kind: service.ItemAnalyzeUploadJobKind, status: service.JobStatusFailed, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			oldJobID := uuid.Must(uuid.NewV7())
			newJobID := uuid.Must(uuid.NewV7())
			batchID := uuid.Must(uuid.NewV7()).String()
			deps := newImportDeps(t)

			wantOutfit := ""
			if tt.outfitID != nil {
				wantOutfit = tt.outfitID.String()
			}
			oldState := jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: sourceURL, OutfitID: wantOutfit, Stage: "fetching"}
			deps.jobs.EXPECT().GetJob(mock.Anything, userID, oldJobID).Return(service.JobSnapshot{
				ID: oldJobID, Kind: tt.kind, Status: tt.status, NeedsOperator: tt.flagged, Payload: importStatePayload(t, oldState),
			}, nil)

			if tt.wantErr == nil || tt.lostRace {
				deps.dispatcher.EXPECT().EnqueueImportLink(mock.Anything, mock.MatchedBy(func(in service.EnqueueImportLinkInput) bool {
					var state jobpayloads.ImportLinkState
					return in.Job.UserID == userID && in.Replaces == oldJobID && in.PageHTML == tt.pageHTML && assert.ObjectsAreEqual(in.OutfitID, tt.outfitID) &&
						json.Unmarshal(in.Job.Payload, &state) == nil && state.SourceURL == sourceURL && state.BatchID == batchID && state.OutfitID == wantOutfit
				})).Return(service.JobSnapshot{
					ID: newJobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
					Payload: importStatePayload(t, jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: sourceURL, OutfitID: wantOutfit, Stage: "queued"}),
				}, tt.wantErr).Once()
			}

			got, err := deps.svc.RetryImport(t.Context(), userID, service.RetryImportInput{JobID: oldJobID, PageHTML: tt.pageHTML})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, newJobID, got.ID)
			assert.Equal(t, sourceURL, got.SourceURL)
			assert.NotEqual(t, service.ImportLinkDedupKey(oldJobID, sourceURL), service.ImportLinkDedupKey(got.ID, sourceURL))
		})
	}
}

type importDeps struct {
	svc          *service.ProductImportService
	scraper      *mocks.MockPageScraper
	extractor    *mocks.MockProductExtractor
	photos       *mocks.MockImageStorage
	transactions *mocks.MockItemTransactions
	jobs         *mocks.MockItemUploadStore
	dispatcher   *mocks.MockImportJobDispatcher
	outfits      *mocks.MockOutfitItemAppender
	objects      *mocks.MockUploadObjectRecorder
}

func newImportDeps(t *testing.T) importDeps {
	t.Helper()

	lister := mocks.NewMockMySizeLister(t)
	lister.EXPECT().ListMySizes(mock.Anything).Return(nil, nil).Maybe()
	return newImportDepsWithSizes(t, lister)
}

func newImportDepsWithSizes(t *testing.T, lister service.MySizeLister) importDeps {
	t.Helper()

	deps := importDeps{
		scraper:      mocks.NewMockPageScraper(t),
		extractor:    mocks.NewMockProductExtractor(t),
		photos:       mocks.NewMockImageStorage(t),
		transactions: mocks.NewMockItemTransactions(t),
		jobs:         mocks.NewMockItemUploadStore(t),
		dispatcher:   mocks.NewMockImportJobDispatcher(t),
		outfits:      mocks.NewMockOutfitItemAppender(t),
		objects:      mocks.NewMockUploadObjectRecorder(t),
	}
	deps.svc = service.NewProductImportService(service.NewProductImportServiceInput{
		Logger:       discardLogger(),
		Scraper:      deps.scraper,
		Extractor:    deps.extractor,
		Photos:       deps.photos,
		Materials:    mocks.NewMockItemQueries(t),
		Transactions: deps.transactions,
		Jobs:         deps.jobs,
		Dispatcher:   deps.dispatcher,
		Outfits:      deps.outfits,
		MySizes:      lister,
		Objects:      deps.objects,
	})
	return deps
}

func importStatePayload(t *testing.T, state jobpayloads.ImportLinkState) []byte {
	t.Helper()

	payload, err := json.Marshal(state)
	require.NoError(t, err)
	return payload
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
