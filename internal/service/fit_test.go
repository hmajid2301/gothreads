package service_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitFitService_SetLevel(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name    string
		level   service.FitLevel
		wantErr error
	}{
		{name: "out of range", level: 6, wantErr: service.ErrInvalidFitLevel},
		{name: "negative", level: -1, wantErr: service.ErrInvalidFitLevel},
		{name: "sets by you", level: service.FitBadly},
		{name: "clears", level: service.FitNone},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			if tt.wantErr == nil {
				d.store.EXPECT().SetItemFit(mock.Anything, service.SetItemFitParams{ItemID: itemID, Level: tt.level, SetBy: service.FitSetByYou}).Return(nil)
				d.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Fit: service.ItemFit{Level: tt.level}}, nil)
			}

			item, err := d.svc.SetLevel(t.Context(), itemID, tt.level)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.level, item.Fit.Level)
		})
	}
}

func TestUnitFitService_UploadFitPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	keyRe := regexp.MustCompile(fmt.Sprintf(`^items/%s/fit/%s/[0-9a-f-]{36}\.png$`, userID, itemID))
	isKey := mock.MatchedBy(func(k string) bool { return keyRe.MatchString(k) })
	dbErr := errors.New("db down")

	tests := []struct {
		name     string
		oldKey   string
		storeErr error
		wantErr  error
	}{
		{name: "new slot"},
		{name: "replacing deletes the old object", oldKey: "items/old.png"},
		{name: "store failure deletes the new object", storeErr: dbErr, wantErr: dbErr},
		{name: "missing item deletes the new object", storeErr: service.ErrItemNotFound, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			var uploaded string
			d.images.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isKey, "image/png").
				Run(func(_ context.Context, _ uuid.UUID, _ []byte, key string, _ string) { uploaded = key }).Return(nil)
			d.store.EXPECT().UpsertFitPhoto(mock.Anything, mock.MatchedBy(func(p service.UpsertFitPhotoParams) bool {
				return p.ItemID == itemID && p.Pose == service.FitPoseArmsUp && keyRe.MatchString(p.ImageKey)
			})).Return(service.FitPhoto{ItemID: itemID, Pose: service.FitPoseArmsUp}, tt.oldKey, tt.storeErr)
			if tt.oldKey != "" {
				d.images.EXPECT().DeleteImage(mock.Anything, tt.oldKey).Return(nil)
			}
			if tt.storeErr != nil {
				d.images.EXPECT().DeleteImage(mock.Anything, isKey).Return(nil)
			}

			photo, err := d.svc.UploadFitPhoto(t.Context(), service.UploadFitPhotoInput{UserID: userID, ItemID: itemID, Pose: service.FitPoseArmsUp, ImageData: testPNG})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, service.FitPoseArmsUp, photo.Pose)
			assert.NotEmpty(t, uploaded)
		})
	}
}

func TestUnitFitService_DeleteFitPhoto(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	d := newFitDeps(t)
	d.store.EXPECT().DeleteFitPhoto(mock.Anything, itemID, service.FitPoseBack).Return("k/back.png", nil)
	d.images.EXPECT().DeleteImage(mock.Anything, "k/back.png").Return(errors.New("s3 down"))

	require.NoError(t, d.svc.DeleteFitPhoto(t.Context(), itemID, service.FitPoseBack))
}

func TestUnitFitService_ListRules(t *testing.T) {
	t.Parallel()

	stored := []service.FitRule{{Name: "Mine", Rule: "Custom"}}
	tests := []struct {
		name  string
		rows  []service.FitRule
		check func(t *testing.T, got []service.FitRule)
	}{
		{name: "defaults when empty", check: func(t *testing.T, got []service.FitRule) {
			t.Helper()
			require.Len(t, got, 5)
			assert.Equal(t, "Shoulders", got[0].Name)
			assert.Equal(t, "Seam sits on the shoulder bone", got[0].Rule)
			assert.Equal(t, "Room to layer", got[4].Name)
			for i, r := range got {
				assert.True(t, r.BuiltIn)
				assert.Equal(t, i, r.Position)
				assert.NotEqual(t, uuid.Nil, r.ID)
			}
		}},
		{name: "stored rules win", rows: stored, check: func(t *testing.T, got []service.FitRule) {
			t.Helper()
			assert.Equal(t, stored, got)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			d.store.EXPECT().ListFitRules(mock.Anything, "Outerwear").Return(tt.rows, nil)
			got, err := d.svc.ListRules(t.Context(), "Outerwear")
			require.NoError(t, err)
			tt.check(t, got)
		})
	}

	for _, c := range service.ItemCategories {
		n := len(service.DefaultFitRules[c])
		assert.True(t, n >= 3 && n <= 5, "%s has %d default rules", c, n)
	}
}

func TestUnitFitService_EditRules(t *testing.T) {
	t.Parallel()

	defaults := service.DefaultFitRules["Outerwear"]
	ruleID := uuid.Must(uuid.NewV7())
	mutation := func(id uuid.UUID) service.FitRuleMutation {
		return service.FitRuleMutation{Category: "Outerwear", ID: id, Defaults: defaults, Max: 20}
	}
	tests := []struct {
		name    string
		expect  func(d fitDeps)
		run     func(svc *service.FitService) ([]service.FitRule, error)
		wantErr error
	}{
		{
			name: "add trims and appends",
			expect: func(d fitDeps) {
				d.store.EXPECT().AddFitRule(mock.Anything, mutation(uuid.Nil), service.FitRule{Name: "Collar", Rule: "Sits flat"}).Return(nil)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.AddRule(t.Context(), "Outerwear", service.FitRule{Name: " Collar ", Rule: " Sits flat "})
			},
		},
		{
			name: "add keeps the guide link",
			expect: func(d fitDeps) {
				d.store.EXPECT().AddFitRule(mock.Anything, mutation(uuid.Nil), mock.MatchedBy(func(r service.FitRule) bool { return r.GuideID != uuid.Nil })).Return(nil)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.AddRule(t.Context(), "Outerwear", service.FitRule{Name: "Length", Rule: "Below the hip", GuideID: uuid.Must(uuid.NewV7())})
			},
		},
		{
			name: "update targets one rule",
			expect: func(d fitDeps) {
				d.store.EXPECT().UpdateFitRule(mock.Anything, mutation(ruleID), service.FitRule{Name: "Shoulder seam", Rule: "On the bone"}).Return(nil)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.UpdateRule(t.Context(), service.UpdateRuleInput{Category: "Outerwear", ID: ruleID, Name: "Shoulder seam", Rule: "On the bone"})
			},
		},
		{
			name: "delete targets one rule",
			expect: func(d fitDeps) {
				d.store.EXPECT().DeleteFitRule(mock.Anything, mutation(defaults[2].ID)).Return(nil)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.DeleteRule(t.Context(), "Outerwear", defaults[2].ID)
			},
		},
		{
			name: "move passes the delta",
			expect: func(d fitDeps) {
				d.store.EXPECT().MoveFitRule(mock.Anything, mutation(ruleID), -1).Return(nil)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.MoveRule(t.Context(), service.MoveRuleInput{Category: "Outerwear", ID: ruleID, Delta: -1})
			},
		},
		{
			name: "stale rule id",
			expect: func(d fitDeps) {
				d.store.EXPECT().UpdateFitRule(mock.Anything, mutation(ruleID), mock.Anything).Return(service.ErrFitRuleNotFound)
			},
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.UpdateRule(t.Context(), service.UpdateRuleInput{Category: "Outerwear", ID: ruleID, Name: "A", Rule: "B"})
			},
			wantErr: service.ErrFitRuleNotFound,
		},
		{
			name: "name too long",
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.AddRule(t.Context(), "Outerwear", service.FitRule{Name: strings.Repeat("a", 33), Rule: "x"})
			},
			wantErr: service.ErrInvalidFitRules,
		},
		{
			name: "blank rule",
			run: func(svc *service.FitService) ([]service.FitRule, error) {
				return svc.UpdateRule(t.Context(), service.UpdateRuleInput{Category: "Outerwear", ID: ruleID, Name: "a", Rule: "  "})
			},
			wantErr: service.ErrInvalidFitRules,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			if tt.expect != nil {
				tt.expect(d)
			}
			if tt.wantErr == nil {
				d.store.EXPECT().ListFitRules(mock.Anything, "Outerwear").Return([]service.FitRule{{ID: ruleID, Name: "Collar"}}, nil)
			}

			got, err := tt.run(d.svc)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []service.FitRule{{ID: ruleID, Name: "Collar"}}, got)
		})
	}
}

func TestUnitFitService_AddLinkGuide(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name      string
		page      service.ProductPage
		scrapeErr error
		wantErr   error
		want      service.FitGuide
	}{
		{name: "unreadable page", scrapeErr: errors.New("403"), wantErr: service.ErrFitGuideUnreadable},
		{
			name: "caps content and uses page title",
			page: service.ProductPage{Details: service.ProductDetails{Title: "How a bomber should fit"}, Text: strings.Repeat("a", 20000)},
			want: service.FitGuide{Category: "Outerwear", ItemID: itemID, Kind: "link", URL: "https://example.com/fit", Title: "How a bomber should fit", Content: strings.Repeat("a", 8000)},
		},
		{
			name: "falls back to host",
			page: service.ProductPage{Text: "short"},
			want: service.FitGuide{Category: "Outerwear", ItemID: itemID, Kind: "link", URL: "https://example.com/fit", Title: "example.com", Content: "short"},
		},
		{name: "empty page", page: service.ProductPage{}, wantErr: service.ErrFitGuideUnreadable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			d.scraper.EXPECT().ScrapePage(mock.Anything, "https://example.com/fit").Return(tt.page, tt.scrapeErr)
			if tt.wantErr == nil {
				d.store.EXPECT().CreateFitGuide(mock.Anything, tt.want).Return(tt.want, nil)
			}

			got, err := d.svc.AddLinkGuide(t.Context(), service.AddLinkGuideInput{Category: "Outerwear", ItemID: itemID, URL: "https://example.com/fit"})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitFitService_PhotoGuide(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	keyRe := regexp.MustCompile(fmt.Sprintf(`^items/%s/fit-guides/[0-9a-f-]{36}\.png$`, userID))
	d := newFitDeps(t)
	d.images.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.MatchedBy(keyRe.MatchString), "image/png").Return(nil)
	d.store.EXPECT().CreateFitGuide(mock.Anything, mock.MatchedBy(func(g service.FitGuide) bool {
		return g.Kind == "photo" && g.Title == "Shoulder reference" && keyRe.MatchString(g.ImageKey)
	})).RunAndReturn(func(_ context.Context, g service.FitGuide) (service.FitGuide, error) { return g, nil })

	guide, err := d.svc.AddPhotoGuide(t.Context(), service.AddPhotoGuideInput{UserID: userID, Category: "Outerwear", Title: " Shoulder reference ", ImageData: testPNG})
	require.NoError(t, err)

	d.store.EXPECT().DeleteFitGuide(mock.Anything, guide.ID).Return(guide, nil)
	d.images.EXPECT().DeleteImage(mock.Anything, guide.ImageKey).Return(nil)
	require.NoError(t, d.svc.DeleteGuide(t.Context(), guide.ID))
}

func TestUnitFitService_LatestFitCheck(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	check := service.FitCheck{ID: uuid.Must(uuid.NewV7()), Tip: "Sleeves a touch long"}
	dbErr := errors.New("db down")

	tests := []struct {
		name    string
		check   service.FitCheck
		err     error
		wantErr error
	}{
		{name: "returns the last saved check", check: check},
		{name: "keeps not found", err: service.ErrFitCheckNotFound, wantErr: service.ErrFitCheckNotFound},
		{name: "wraps other errors", err: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newFitDeps(t)
			d.store.EXPECT().LatestSavedFitCheck(t.Context(), itemID).Return(tt.check, tt.err)

			got, err := d.svc.LatestFitCheck(t.Context(), itemID)

			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.check, got)
		})
	}
}

type fitDeps struct {
	svc        *service.FitService
	store      *mocks.MockFitStore
	items      *mocks.MockFitItemGetter
	images     *mocks.MockImageStorage
	scraper    *mocks.MockFitPageScraper
	analyzer   *mocks.MockFitAnalyzer
	jobs       *mocks.MockFitJobs
	dispatcher *mocks.MockFitJobDispatcher
}

func newFitDeps(t *testing.T) fitDeps {
	t.Helper()

	d := fitDeps{
		store:      mocks.NewMockFitStore(t),
		items:      mocks.NewMockFitItemGetter(t),
		images:     mocks.NewMockImageStorage(t),
		scraper:    mocks.NewMockFitPageScraper(t),
		analyzer:   mocks.NewMockFitAnalyzer(t),
		jobs:       mocks.NewMockFitJobs(t),
		dispatcher: mocks.NewMockFitJobDispatcher(t),
	}
	d.svc = service.NewFitService(service.FitServiceInput{
		Store: d.store, Items: d.items, Images: d.images, Scraper: d.scraper,
		Analyzer: d.analyzer, Jobs: d.jobs, Dispatcher: d.dispatcher,
	})
	return d
}
