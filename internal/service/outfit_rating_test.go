package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitRatingReplay(t *testing.T) {
	t.Parallel()

	golden, err := os.ReadFile("testdata/outfit_rating_v0.json")
	require.NoError(t, err)
	withHarmony, err := os.ReadFile("testdata/outfit_rating_v2_harmony.json")
	require.NoError(t, err)
	blazerID := uuid.FromStringOrNil("0194a3f0-0000-7000-8000-000000000001")
	teeID := uuid.FromStringOrNil("0194a3f0-0000-7000-8000-000000000002")

	tests := []struct {
		name       string
		result     []byte
		wantType   service.OutfitAIEventType
		wantRating *service.OutfitRatingResult
		wantInCard []string
		notInCard  []string
	}{
		{
			name:     "stored JSON without a version",
			result:   golden,
			wantType: service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{
				V: 1, Score: 7, Feedback: "Good balance of tones",
				Strengths: []string{"Navy and tan pair well"}, Improvements: []string{"Swap the trainers for loafers"},
			},
			wantInCard: []string{">7<", "Good balance of tones", "Navy and tan pair well", "Swap the trainers for loafers"},
			notInCard:  []string{"Colours", "data-harmony"},
		},
		{
			name:     "harmony from photos",
			result:   withHarmony,
			wantType: service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{
				V: 2, Score: 8, Feedback: "Sharp and calm", Strengths: []string{"Clean lines"}, Improvements: []string{"Add texture"},
				ItemIDs: []uuid.UUID{blazerID, teeID}, PhotoCount: 2,
				Harmony: &service.OutfitHarmony{
					Score: 7, Source: service.HarmonySourcePhotos, Scheme: "complementary", Reason: "Rust tends to lift the navy.",
					Palette: []service.HarmonyColour{
						{ItemID: blazerID, Name: "Navy Blazer", Colour: "navy", Swatch: "Navy"},
						{ItemID: teeID, Name: "Rust Tee", Colour: "rust", Swatch: "Orange"},
					},
					Swaps: []service.HarmonySwap{{ItemID: teeID, Name: "Rust Tee", Hint: "A cream tee keeps it softer."}},
				},
			},
			wantInCard: []string{
				"Colours", ">7<", `data-harmony="photos"`, "Complementary", "Rust tends to lift the navy.",
				"bg-swatch-navy", "bg-swatch-orange", ">navy<", ">Rust Tee<", "Rust Tee:", "A cream tee keeps it softer.",
			},
			notInCard: []string{"from colour rules"},
		},
		{
			name:     "harmony from colour rules",
			result:   []byte(`{"v":1,"score":5,"feedback":"ok","harmony":{"score":7,"source":"rules","reason":"Red and pink tend to clash (Red Tee, Pink Trousers).","palette":[{"item_id":"0194a3f0-0000-7000-8000-000000000001","name":"Red Tee","colour":"Red","swatch":"Red"}]}}`),
			wantType: service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{V: 1, Score: 5, Feedback: "ok", Harmony: &service.OutfitHarmony{
				Score: 7, Source: service.HarmonySourceRules, Reason: "Red and pink tend to clash (Red Tee, Pink Trousers).",
				Palette: []service.HarmonyColour{{ItemID: blazerID, Name: "Red Tee", Colour: "Red", Swatch: "Red"}},
			}},
			wantInCard: []string{"Colours", `data-harmony="rules"`, "Red and pink tend to clash", "bg-swatch-red", "from colour rules"},
			notInCard:  []string{"Colour swaps", "No clear scheme"},
		},
		{
			name:       "unknown fields are ignored",
			result:     []byte(`{"v":1,"score":4,"feedback":"ok","mood":{"score":3}}`),
			wantType:   service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{V: 1, Score: 4, Feedback: "ok"},
			wantInCard: []string{">4<", "ok"},
		},
		{name: "junk", result: []byte(`not json`), wantType: service.OutfitAIEventRateFailed},
		{name: "incompatible shape", result: []byte(`{"score":"high"}`), wantType: service.OutfitAIEventRateFailed},
		{name: "unknown version", result: []byte(`{"v":2,"score":9}`), wantType: service.OutfitAIEventRateFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			lister := mocks.NewMockItemLister(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitSuggestJobKind, int32(10)).Return(nil, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitRateJobKind, int32(10)).Return([]service.JobSnapshot{
				{ID: uuid.Must(uuid.NewV7()), Status: service.JobStatusCompleted, Result: tt.result, UpdatedAt: time.Now()},
			}, nil)
			svc := service.NewOutfitService(discardLogger(), nil, lister, nil, nil, jobs, nil)

			events, err := svc.ListRecentOutfitAIEvents(t.Context(), userID, 10)

			require.NoError(t, err)
			require.Len(t, events, 1)
			assert.Equal(t, tt.wantType, events[0].Type)
			assert.Equal(t, tt.wantRating, events[0].Rating)
			if tt.wantRating == nil {
				assert.Equal(t, "AI rating unavailable. Please try again.", events[0].Message)
				return
			}
			var card bytes.Buffer
			require.NoError(t, pages.OutfitAIRateAppliedEvent(*events[0].Rating).Render(t.Context(), &card))
			for _, s := range tt.wantInCard {
				assert.Contains(t, card.String(), s)
			}
			for _, s := range tt.notInCard {
				assert.NotContains(t, card.String(), s)
			}
		})
	}
}

func TestUnitProcessRateOutfitJobStoresVersionedResult(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	lister := mocks.NewMockItemLister(t)
	rater := mocks.NewMockOutfitRater(t)
	jobs := mocks.NewMockOutfitJobStore(t)
	lister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{{ID: itemID, Name: "Tee"}}, nil)
	rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).Return(ai.OutfitRating{
		Score: 8, Feedback: "Sharp", Strengths: []string{"Fit"}, Improvements: []string{"Belt"},
	}, nil)
	userID := uuid.Must(uuid.NewV7())
	jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Kind: service.OutfitRateJobKind}, nil)
	jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
	var stored []byte
	jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.MarkJobCompletedInput) error {
		stored = in.Result
		return nil
	})
	svc := service.NewOutfitService(discardLogger(), nil, lister, nil, rater, jobs, nil)

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	err := svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{JobID: jobID, ItemIDs: []uuid.UUID{itemID}})

	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(stored, &got))
	assert.Equal(t, map[string]any{
		"v": float64(1), "score": float64(8), "feedback": "Sharp",
		"strengths": []any{"Fit"}, "improvements": []any{"Belt"},
	}, got)
}

func TestUnitProcessRateOutfitJobHarmony(t *testing.T) {
	t.Parallel()

	failure := errors.New("vision model unavailable")
	withPhotos := mock.MatchedBy(func(in ai.RateOutfitInput) bool { return len(in.Photos) > 0 })
	withoutPhotos := mock.MatchedBy(func(in ai.RateOutfitInput) bool { return len(in.Photos) == 0 })
	rating := ai.OutfitRating{Score: 6, Feedback: "Fine", Strengths: []string{}, Improvements: []string{}}

	tests := []struct {
		name         string
		items        []harmonyTestItem
		outfitPhotos int
		overrides    []service.ColourOverride
		rate         func(rater *mocks.MockOutfitRater, items []service.Item)
		wantErr      bool
		wantPhotos   int
		wantHarmony  func(items []service.Item) *service.OutfitHarmony
	}{
		{
			name:         "covers go first with refs and the cap is 8",
			items:        repeatHarmonyItems(9, harmonyTestItem{swatch: "Navy", cover: true}),
			outfitPhotos: 1,
			rate: func(rater *mocks.MockOutfitRater, items []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, mock.MatchedBy(func(in ai.RateOutfitInput) bool {
					if len(in.Items) != 9 || len(in.Photos) != service.AIActions[service.AIOutfitRate].MaxPhotos {
						return false
					}
					for i, photo := range in.Photos {
						if photo.ItemRef != i+1 || photo.Label != fmt.Sprintf("#%d cover: %s", i+1, items[i].Name) {
							return false
						}
					}
					return true
				})).Return(ai.OutfitRating{Score: 7, Feedback: "Calm", Harmony: &ai.RatingHarmony{
					Score: 9, Scheme: "neutral", Reason: "All navy.",
					Palette: []ai.HarmonyColour{{Ref: 9, Colour: "navy"}, {Ref: 12, Colour: "red"}},
					Swaps:   []ai.HarmonySwap{{Ref: 1, Hint: "Add white"}},
				}}, nil).Once()
			},
			wantPhotos: 8,
			wantHarmony: func(items []service.Item) *service.OutfitHarmony {
				return &service.OutfitHarmony{
					Score: 9, Source: service.HarmonySourcePhotos, Scheme: "neutral", Reason: "All navy.",
					Palette: []service.HarmonyColour{{ItemID: items[8].ID, Name: items[8].Name, Colour: "navy", Swatch: "Navy"}},
					Swaps:   []service.HarmonySwap{{ItemID: items[0].ID, Name: items[0].Name, Hint: "Add white"}},
				}
			},
		},
		{
			name:         "outfit photos fill the room after covers",
			items:        []harmonyTestItem{{swatch: "Navy", cover: true}, {swatch: "White"}},
			outfitPhotos: 2,
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, mock.MatchedBy(func(in ai.RateOutfitInput) bool {
					return len(in.Photos) == 3 && in.Photos[0].ItemRef == 1 && in.Photos[1].Label == "Outfit photo 1" && in.Photos[1].ItemRef == 0 && in.Photos[2].Label == "Outfit photo 2"
				})).Return(ai.OutfitRating{Score: 7, Feedback: "Calm", Harmony: &ai.RatingHarmony{Score: 8, Scheme: "neutral"}}, nil).Once()
			},
			wantPhotos: 3,
			wantHarmony: func([]service.Item) *service.OutfitHarmony {
				return &service.OutfitHarmony{Score: 8, Source: service.HarmonySourcePhotos, Scheme: "neutral"}
			},
		},
		{
			name:  "a reply without harmony uses colour rules",
			items: []harmonyTestItem{{swatch: "Red", cover: true}, {swatch: "Pink", cover: true}},
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, withPhotos).Return(rating, nil).Once()
			},
			wantPhotos:  2,
			wantHarmony: rulesHarmonyWant(7, "Red and pink tend to clash (Item 1, Item 2)."),
		},
		{
			name:  "a failed vision call falls back to item details and colour rules",
			items: []harmonyTestItem{{swatch: "Red", cover: true}, {swatch: "Pink", cover: true}},
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, withPhotos).Return(ai.OutfitRating{}, failure).Once()
				rater.EXPECT().RateOutfit(mock.Anything, withoutPhotos).Return(rating, nil).Once()
			},
			wantHarmony: rulesHarmonyWant(7, "Red and pink tend to clash (Item 1, Item 2)."),
		},
		{
			name:      "no photos uses colour rules with the user's overrides",
			items:     []harmonyTestItem{{swatch: "Red"}, {swatch: "Pink"}},
			overrides: []service.ColourOverride{{A: "Pink", B: "Red", Verdict: "fine"}},
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, withoutPhotos).Return(rating, nil).Once()
			},
			wantHarmony: rulesHarmonyWant(10, "Every colour pair works together."),
		},
		{
			name:  "fewer than two swatches has no harmony",
			items: []harmonyTestItem{{swatch: "Red"}, {}},
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, withoutPhotos).Return(rating, nil).Once()
			},
			wantHarmony: func([]service.Item) *service.OutfitHarmony { return nil },
		},
		{
			name:  "the job fails when the text retry fails too",
			items: []harmonyTestItem{{swatch: "Red", cover: true}, {swatch: "Pink"}},
			rate: func(rater *mocks.MockOutfitRater, _ []service.Item) {
				rater.EXPECT().RateOutfit(mock.Anything, withPhotos).Return(ai.OutfitRating{}, failure).Once()
				rater.EXPECT().RateOutfit(mock.Anything, withoutPhotos).Return(ai.OutfitRating{}, failure).Once()
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			owner, outfitID, jobID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			items := make([]service.Item, len(tt.items))
			ids := make([]uuid.UUID, len(tt.items))
			for i, fixture := range tt.items {
				items[i] = service.Item{ID: uuid.Must(uuid.NewV7()), UserID: owner, Name: fmt.Sprintf("Item %d", i+1), ColorSwatch: fixture.swatch}
				if fixture.cover {
					items[i].ImageURL = fmt.Sprintf("/images/items/%s/cover-%d.png", owner, i)
				}
				ids[i] = items[i].ID
			}
			queries := mocks.NewMockOutfitQueries(t)
			lister := mocks.NewMockItemLister(t)
			rater := mocks.NewMockOutfitRater(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			images := mocks.NewMockImageStorage(t)
			overrides := mocks.NewMockColourOverrideStore(t)
			payload, err := json.Marshal(jobpayloads.OutfitRateState{ItemIDs: ids})
			require.NoError(t, err)
			jobs.EXPECT().GetJob(mock.Anything, owner, jobID).Return(service.JobSnapshot{
				Kind: service.OutfitRateJobKind, ResourceType: "outfit", ResourceID: outfitID, HasResource: true, Payload: payload,
			}, nil)
			jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{ID: outfitID, UserID: owner}, nil)
			var rows []db.ListOutfitPhotosRow
			for i := range tt.outfitPhotos {
				rows = append(rows, db.ListOutfitPhotosRow{ID: uuid.Must(uuid.NewV7()), ImageUrl: fmt.Sprintf("/images/outfit-photos/%s/p%d.png", outfitID, i)})
			}
			queries.EXPECT().ListOutfitPhotos(mock.Anything, outfitID).Return(rows, nil)
			lister.EXPECT().ListItemsByID(mock.Anything, ids).Return(items, nil)
			images.EXPECT().GetImage(mock.Anything, mock.Anything).Return(harmonyTestPNG(t), "image/png", nil).Maybe()
			overrides.EXPECT().ListColourOverrides(mock.Anything).Return(tt.overrides, nil).Maybe()
			tt.rate(rater, items)
			var stored []byte
			if tt.wantErr {
				jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, mock.Anything).Return(service.JobSnapshot{}, nil)
			} else {
				jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.MarkJobCompletedInput) error {
					stored = in.Result
					return nil
				})
			}
			svc := service.NewOutfitService(discardLogger(), queries, lister, nil, rater, jobs, nil).WithPhotoStorage(images).WithColourOverrides(overrides)

			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			err = svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{JobID: jobID})

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			var got service.OutfitRatingResult
			require.NoError(t, json.Unmarshal(stored, &got))
			assert.Equal(t, tt.wantPhotos, got.PhotoCount)
			assert.Equal(t, tt.wantHarmony(items), got.Harmony)
		})
	}
}

func TestUnitOutfitService_SetManualRating(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name      string
		score     *int
		rows      int64
		wantWrite bool
		wantScore *int16
		wantErr   error
	}{
		{name: "zero", score: new(0), rows: 1, wantWrite: true, wantScore: new(int16(0))},
		{name: "ten", score: new(10), rows: 1, wantWrite: true, wantScore: new(int16(10))},
		{name: "clear", rows: 1, wantWrite: true},
		{name: "below range", score: new(-1), wantErr: service.ErrInvalidOutfitRating},
		{name: "above range", score: new(11), wantErr: service.ErrInvalidOutfitRating},
		{name: "missing, draft or foreign", score: new(5), rows: 0, wantWrite: true, wantScore: new(int16(5)), wantErr: service.ErrOutfitNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			if tt.wantWrite {
				store.EXPECT().SetOutfitManualRating(mock.Anything, db.SetOutfitManualRatingParams{
					Score: tt.wantScore, OutfitID: outfitID, Owner: userID,
				}).Return(tt.rows, nil)
			}
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

			err := svc.SetManualRating(ctx, service.SetManualRatingInput{OutfitID: outfitID, Score: tt.score})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

type harmonyTestItem struct {
	swatch string
	cover  bool
}

func repeatHarmonyItems(n int, item harmonyTestItem) []harmonyTestItem {
	out := make([]harmonyTestItem, n)
	for i := range out {
		out[i] = item
	}
	return out
}

func rulesHarmonyWant(score int, reason string) func([]service.Item) *service.OutfitHarmony {
	return func(items []service.Item) *service.OutfitHarmony {
		palette := make([]service.HarmonyColour, len(items))
		for i, item := range items {
			palette[i] = service.HarmonyColour{ItemID: item.ID, Name: item.Name, Colour: item.ColorSwatch, Swatch: item.ColorSwatch}
		}
		return &service.OutfitHarmony{Score: score, Source: service.HarmonySourceRules, Reason: reason, Palette: palette}
	}
}

func harmonyTestPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 64))))
	return buf.Bytes()
}
