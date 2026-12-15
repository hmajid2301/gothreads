package service_test

import (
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
	"gothreads/internal/service/mocks"
)

func TestUnitProcessImport(t *testing.T) {
	t.Parallel()

	const sourceURL = "https://shop.example/p/1"
	fullPage := service.ProductPage{
		Details: service.ProductDetails{
			Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy",
			Description: "Slim chinos.", Materials: []service.Material{{Name: "Cotton"}},
			ImageURLs: []string{"https://cdn.example.com/img.png"},
		},
		Text: "Title: Chinos",
	}

	tests := []struct {
		name         string
		pageHTML     string
		withOutfit   bool
		page         service.ProductPage
		pageErr      error
		extract      *ai.ProductExtract
		wantCategory string
		wantFailure  string
		wantReason   string
		wantStages   []string
	}{
		{
			name:         "success saves draft item",
			page:         fullPage,
			wantCategory: "Bottoms",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "ai fills category",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Tee"}, Text: "Title: Tee"},
			extract:      &ai.ProductExtract{Category: "Tops"},
			wantCategory: "Tops",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:         "empty category saved as draft",
			page:         service.ProductPage{Details: service.ProductDetails{Title: "Thing"}, Text: "Title: Thing"},
			extract:      &ai.ProductExtract{},
			wantCategory: "",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:        "scraper error",
			pageErr:     service.ErrProductPageUnavailable,
			wantFailure: "Couldn't read that page",
			wantStages:  []string{"fetching"},
		},
		{
			name:        "blocked shop suggests pasting",
			pageErr:     fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageBlocked),
			wantFailure: "This shop blocks automatic reading. Paste the page source instead.",
			wantReason:  "blocked",
			wantStages:  []string{"fetching"},
		},
		{
			name:        "missing page",
			pageErr:     fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageNotFound),
			wantFailure: "Page not found. Check the link is right.",
			wantReason:  "not_found",
			wantStages:  []string{"fetching"},
		},
		{
			name:        "slow shop",
			pageErr:     fmt.Errorf("%w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout),
			wantFailure: "The shop took too long to respond",
			wantReason:  "timeout",
			wantStages:  []string{"fetching"},
		},
		{
			name:        "pasted html parse error",
			pageHTML:    "<html>",
			pageErr:     service.ErrInvalidProductURL,
			wantFailure: "Couldn't read that page source",
			wantStages:  []string{"fetching"},
		},
		{
			name:         "pasted html success",
			pageHTML:     "<html>",
			page:         fullPage,
			wantCategory: "Bottoms",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
		{
			name:        "no details",
			page:        service.ProductPage{Text: "nothing"},
			extract:     &ai.ProductExtract{},
			wantFailure: "No product details found on that page",
			wantReason:  "no_details",
			wantStages:  []string{"fetching", "reading"},
		},
		{
			name:        "no details in pasted html",
			pageHTML:    "<html>",
			page:        service.ProductPage{Text: "nothing"},
			extract:     &ai.ProductExtract{},
			wantFailure: "No product details found in that page source",
			wantReason:  "no_details",
			wantStages:  []string{"fetching", "reading"},
		},
		{
			name:         "outfit gets new item",
			page:         fullPage,
			withOutfit:   true,
			wantCategory: "Bottoms",
			wantStages:   []string{"fetching", "reading", "saving_photo"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			jobID := uuid.Must(uuid.NewV7())
			batchID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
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
				Payload: importStatePayload(t, jobpayloads.ImportLinkState{BatchID: batchID.String(), SourceURL: sourceURL, OutfitID: outfitIDString, Stage: "queued"}),
			}, nil)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)

			var stages []string
			var createdRecorded, reasonRecorded string
			deps.jobs.EXPECT().UpdateJobPayload(mock.Anything, jobID, mock.Anything).RunAndReturn(func(_ context.Context, _ uuid.UUID, payload []byte) error {
				var state jobpayloads.ImportLinkState
				require.NoError(t, json.Unmarshal(payload, &state))
				assert.Equal(t, batchID.String(), state.BatchID)
				assert.Equal(t, sourceURL, state.SourceURL)
				assert.Equal(t, outfitIDString, state.OutfitID)
				assert.Equal(t, tt.pageHTML != "", state.Pasted)
				if state.CreatedItemID != "" {
					createdRecorded = state.CreatedItemID
					return nil
				}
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
				deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, tt.wantFailure).Return(service.JobSnapshot{}, nil)
			} else {
				if len(tt.page.Details.ImageURLs) > 0 {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.page.Details.ImageURLs[0]).Return(testPNG, "image/png", nil)
					deps.photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, "image/png").Return(nil)
				}
				deps.items.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemInput) bool {
					return in.IsDraft && in.Category == tt.wantCategory && in.SourceURL == sourceURL && in.Name != ""
				})).Return(created, nil)
				if outfitID != nil {
					deps.outfits.EXPECT().AddItemToOutfit(mock.Anything, *outfitID, created.ID).Return(nil)
				}
				deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
					return in.ID == jobID && in.ResourceType == "item" && in.ResourceID == created.ID
				})).Return(nil)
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
				return
			}
			require.NoError(t, err)
			assert.True(t, got.IsDraft)
			assert.Equal(t, tt.wantCategory, got.Category)
			assert.Equal(t, created.ID.String(), createdRecorded)
		})
	}
}

func TestUnitProcessImportFlagsMissingPhoto(t *testing.T) {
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
			var photoMissing *bool
			deps.jobs.EXPECT().UpdateJobPayload(mock.Anything, jobID, mock.Anything).RunAndReturn(func(_ context.Context, _ uuid.UUID, payload []byte) error {
				var state jobpayloads.ImportLinkState
				require.NoError(t, json.Unmarshal(payload, &state))
				if state.CreatedItemID != "" {
					photoMissing = &state.PhotoMissing
				}
				return nil
			})
			deps.scraper.EXPECT().ScrapePage(mock.Anything, sourceURL).Return(page, nil)
			deps.extractor.EXPECT().ExtractProduct(mock.Anything, mock.Anything).Return(ai.ProductExtract{}, nil).Maybe()
			if len(tt.imageURLs) > 0 {
				if tt.imageErr != nil {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.imageURLs[0]).Return(nil, "", tt.imageErr)
				} else {
					deps.scraper.EXPECT().FetchImage(mock.Anything, tt.imageURLs[0]).Return(testPNG, "image/png", nil)
					deps.photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, "image/png").Return(nil)
				}
			}
			deps.items.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{ID: uuid.Must(uuid.NewV7()), IsDraft: true}, nil)
			deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).Return(nil)

			_, err := deps.svc.ProcessImport(ctx, service.ProcessImportInput{JobID: jobID, SourceURL: sourceURL})
			require.NoError(t, err)
			require.NotNil(t, photoMissing)
			assert.Equal(t, tt.want, *photoMissing)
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
			deps.items.EXPECT().GetItem(mock.Anything, item.ID).Return(item, nil)
			if tt.outfitID != nil {
				deps.outfits.EXPECT().AddItemToOutfit(mock.Anything, *tt.outfitID, item.ID).Return(nil)
			}
			deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
				return in.ID == jobID && in.ResourceID == item.ID
			})).Return(nil)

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
				deps.outfits.EXPECT().DraftOutfitExists(mock.Anything, *tt.outfitID).Return(!tt.outfitMissing, nil).Once()
			}

			wantOutfit := ""
			if tt.outfitID != nil {
				wantOutfit = tt.outfitID.String()
			}

			var batchIDs []string
			for i, url := range tt.wantURLs {
				jobID := uuid.Must(uuid.NewV7())
				riverID := int64(i + 1)
				deps.jobs.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
					var state jobpayloads.ImportLinkState
					if err := json.Unmarshal(in.Payload, &state); err != nil {
						return false
					}
					if in.Label != url || state.SourceURL != url {
						return false
					}
					batchIDs = append(batchIDs, state.BatchID)
					return in.UserID == userID && in.Kind == service.ItemImportLinkJobKind && in.Status == service.JobStatusPending &&
						state.Stage == string(service.ImportStageQueued) && state.OutfitID == wantOutfit
				})).Return(service.JobSnapshot{ID: jobID, Kind: service.ItemImportLinkJobKind}, nil).Once()
				deps.dispatcher.EXPECT().EnqueueImportLink(mock.Anything, service.EnqueueImportLinkInput{
					UserID: userID, JobID: jobID, SourceURL: url, OutfitID: tt.outfitID,
				}).Return(riverID, tt.enqueueErr).Once()
				if tt.enqueueErr != nil {
					deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "Couldn't start that import").Return(service.JobSnapshot{
						ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusFailed, ErrorMessage: "Couldn't start that import",
						Payload: importStatePayload(t, jobpayloads.ImportLinkState{SourceURL: url, Stage: "queued"}),
					}, nil).Once()
					continue
				}
				deps.jobs.EXPECT().SetJobQueued(mock.Anything, jobID, riverID).Return(service.JobSnapshot{
					ID: jobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
					Payload: importStatePayload(t, jobpayloads.ImportLinkState{SourceURL: url, OutfitID: wantOutfit, Stage: "queued"}),
				}, nil).Once()
			}

			got, err := deps.svc.QueueImports(t.Context(), userID, service.QueueImportsInput{Links: tt.links, OutfitID: tt.outfitID})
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
		wantErr  error
	}{
		{name: "retry fetch", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed},
		{name: "concurrent retry already claimed", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed, lostRace: true, wantErr: service.ErrImportNotRetryable},
		{name: "retry with pasted html", kind: service.ItemImportLinkJobKind, status: service.JobStatusFailed, pageHTML: "<html>page</html>", outfitID: &outfitID},
		{name: "not failed", kind: service.ItemImportLinkJobKind, status: service.JobStatusProcessing, wantErr: service.ErrImportNotRetryable},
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
				ID: oldJobID, Kind: tt.kind, Status: tt.status, Payload: importStatePayload(t, oldState),
			}, nil)

			if tt.lostRace {
				deps.jobs.EXPECT().CreateJob(mock.Anything, mock.Anything).Return(service.JobSnapshot{ID: newJobID, Kind: service.ItemImportLinkJobKind}, nil)
				deps.jobs.EXPECT().ClaimImportRetry(mock.Anything, oldJobID, newJobID).Return(false, nil)
				deps.jobs.EXPECT().DeleteJob(mock.Anything, newJobID).Return(nil)
			}
			if tt.wantErr == nil {
				deps.jobs.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
					var state jobpayloads.ImportLinkState
					return json.Unmarshal(in.Payload, &state) == nil && state.SourceURL == sourceURL &&
						state.BatchID == batchID && state.OutfitID == wantOutfit && in.Kind == service.ItemImportLinkJobKind
				})).Return(service.JobSnapshot{ID: newJobID, Kind: service.ItemImportLinkJobKind}, nil)
				deps.jobs.EXPECT().ClaimImportRetry(mock.Anything, oldJobID, newJobID).Return(true, nil)
				deps.dispatcher.EXPECT().EnqueueImportLink(mock.Anything, service.EnqueueImportLinkInput{
					UserID: userID, JobID: newJobID, SourceURL: sourceURL, PageHTML: tt.pageHTML, OutfitID: tt.outfitID,
				}).Return(int64(7), nil)
				deps.jobs.EXPECT().SetJobQueued(mock.Anything, newJobID, int64(7)).Return(service.JobSnapshot{
					ID: newJobID, Kind: service.ItemImportLinkJobKind, Status: service.JobStatusQueued,
					Payload: importStatePayload(t, jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: sourceURL, OutfitID: wantOutfit, Stage: "queued"}),
				}, nil)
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
	svc        *service.ProductImportService
	scraper    *mocks.MockPageScraper
	extractor  *mocks.MockProductExtractor
	photos     *mocks.MockImageStorage
	items      *mocks.MockItemStore
	jobs       *mocks.MockItemUploadStore
	dispatcher *mocks.MockImportJobDispatcher
	outfits    *mocks.MockOutfitItemAppender
}

func newImportDeps(t *testing.T) importDeps {
	t.Helper()

	deps := importDeps{
		scraper:    mocks.NewMockPageScraper(t),
		extractor:  mocks.NewMockProductExtractor(t),
		photos:     mocks.NewMockImageStorage(t),
		items:      mocks.NewMockItemStore(t),
		jobs:       mocks.NewMockItemUploadStore(t),
		dispatcher: mocks.NewMockImportJobDispatcher(t),
		outfits:    mocks.NewMockOutfitItemAppender(t),
	}
	deps.svc = service.NewProductImportService(service.NewProductImportServiceInput{
		Logger:     discardLogger(),
		Scraper:    deps.scraper,
		Extractor:  deps.extractor,
		Photos:     deps.photos,
		Items:      deps.items,
		Jobs:       deps.jobs,
		Dispatcher: deps.dispatcher,
		Outfits:    deps.outfits,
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
