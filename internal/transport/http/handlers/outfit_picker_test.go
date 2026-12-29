package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitShowBuilderPicker(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", ColorSwatch: "White", Formality: "casual"}
	oxford := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", ColorSwatch: "Light blue", Formality: "smart"}
	redTee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Red Tee", Category: "Tops", ColorSwatch: "Red", Formality: "casual"}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Pink Chinos", Category: "Bottoms", ColorSwatch: "Pink"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chelsea Boots", Category: "Shoes"}
	foundersGroup := uuid.Must(uuid.NewV7())
	foundersWashing := service.Item{ID: foundersGroup, GroupID: &foundersGroup, Name: "The Founders Tee", Category: "Tops", InWash: true}
	foundersClean := service.Item{ID: uuid.Must(uuid.NewV7()), GroupID: &foundersGroup, Name: "The Founders Tee", Category: "Tops"}
	items := []service.Item{tee, oxford, redTee, chinos, boots, foundersWashing, foundersClean}
	today := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	lastWorn := map[uuid.UUID]time.Time{tee.ID: today.AddDate(0, 0, -2)}
	collectionID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		query      url.Values
		members    []uuid.UUID
		wantStatus int
		want       []string
		notWant    []string
	}{
		{
			name:       "filters to the slot's category",
			query:      url.Values{"slot": {"Tops"}},
			wantStatus: http.StatusOK,
			want:       []string{`data-picker-slot="Tops"`, "Choose a top", `aria-label="White Tee"`, `aria-label="Oxford Shirt"`, `aria-label="Red Tee"`, `@click="pickFromPicker($el.dataset)"`},
			notWant:    []string{"Pink Chinos", "Chelsea Boots"},
		},
		{
			name:       "greys out pieces already in the outfit",
			query:      url.Values{"slot": {"Tops"}, "selected": {fmt.Sprintf("%s,not-a-uuid,%s", oxford.ID, chinos.ID)}},
			wantStatus: http.StatusOK,
			want:       []string{`aria-pressed="true" aria-label="Oxford Shirt (in this outfit)"`, `aria-pressed="false" aria-label="White Tee"`, "In outfit"},
		},
		{
			name:       "goes-with chip offers the other slot's piece and filters clashes",
			query:      url.Values{"slot": {"Tops"}, "selected": {chinos.ID.String()}, "goes": {"1"}},
			wantStatus: http.StatusOK,
			want:       []string{"Goes with Pink Chinos", `aria-label="White Tee"`, `aria-label="Oxford Shirt"`},
			notWant:    []string{`aria-label="Red Tee"`},
		},
		{
			name:       "not worn lately keeps stale pieces only",
			query:      url.Values{"slot": {"Tops"}, "notworn": {"1"}},
			wantStatus: http.StatusOK,
			want:       []string{"Not worn lately", `aria-label="Oxford Shirt"`, "never worn"},
			notWant:    []string{`aria-label="White Tee"`},
		},
		{
			name:       "formality chips come from the slot's items",
			query:      url.Values{"slot": {"Tops"}, "formality": {"smart"}},
			wantStatus: http.StatusOK,
			want:       []string{">Casual", ">Smart", `aria-label="Oxford Shirt"`},
			notWant:    []string{`aria-label="White Tee"`, ">Formal"},
		},
		{
			name:       "search narrows results",
			query:      url.Values{"slot": {"Tops"}, "q": {"oxford"}},
			wantStatus: http.StatusOK,
			want:       []string{`aria-label="Oxford Shirt"`, `value="oxford"`},
			notWant:    []string{`aria-label="White Tee"`},
		},
		{
			name:       "layer mode keeps the flag in chip links",
			query:      url.Values{"slot": {"Tops"}, "layer": {"1"}},
			wantStatus: http.StatusOK,
			want:       []string{"Layer another top", "layer=1"},
		},
		{
			name:       "collection only keeps its members",
			query:      url.Values{"slot": {"Tops"}, "collection": {collectionID.String()}, "only": {"1"}},
			members:    []uuid.UUID{oxford.ID},
			wantStatus: http.StatusOK,
			want:       []string{`aria-label="Oxford Shirt"`, "only=1"},
			notWant:    []string{`aria-label="White Tee"`, `aria-label="Red Tee"`},
		},
		{
			name:       "selected ignores pieces the user does not own",
			query:      url.Values{"slot": {"Bottoms"}, "selected": {uuid.Must(uuid.NewV7()).String()}},
			wantStatus: http.StatusOK,
			want:       []string{`aria-pressed="false" aria-label="Pink Chinos"`},
			notWant:    []string{"In outfit", "Goes with"},
		},
		{
			name:       "copies fold into one tile on a clean copy",
			query:      url.Values{"slot": {"Tops"}},
			wantStatus: http.StatusOK,
			want:       []string{fmt.Sprintf(`id="builder-picker-item-%s"`, foundersClean.ID), `aria-pressed="false" aria-label="The Founders Tee, 2 copies"`, "×2", "4 tops"},
			notWant:    []string{fmt.Sprintf(`id="builder-picker-item-%s"`, foundersWashing.ID)},
		},
		{
			name:       "the copy already in the outfit stays selected",
			query:      url.Values{"slot": {"Tops"}, "selected": {foundersWashing.ID.String()}},
			wantStatus: http.StatusOK,
			want:       []string{fmt.Sprintf(`id="builder-picker-item-%s"`, foundersWashing.ID), `aria-pressed="true" aria-label="The Founders Tee, 2 copies (in this outfit)"`},
			notWant:    []string{fmt.Sprintf(`id="builder-picker-item-%s"`, foundersClean.ID)},
		},
		{
			name:       "unknown slot is rejected",
			query:      url.Values{"slot": {"Hats"}},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather := setupOutfitMockTest(t)
			lister := mocks.NewMockLastWornLister(t)
			handler.WithLastWorn(lister)
			if tt.members != nil {
				collections := mocks.NewMockOutfitCollections(t)
				handler.WithCollections(collections)
				collections.EXPECT().Summary(mock.Anything, collectionID).Return(service.Collection{ID: collectionID, Name: "Capsule"}, nil)
				collections.EXPECT().MemberIDs(mock.Anything, collectionID).Return(tt.members, nil)
			}
			if tt.wantStatus == http.StatusOK {
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(items, nil)
				svc.EXPECT().ColourHarmonies(mock.Anything).Return(outfitformula.EffectiveHarmonies(nil)).Maybe()
				lister.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			}
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new/picker?%s", tt.query.Encode()), nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(9*time.Hour)))
			w := httptest.NewRecorder()

			handler.ShowBuilderPicker(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, body, s)
			}
		})
	}
}

func TestUnitShowBuilderPickerListError(t *testing.T) {
	t.Parallel()

	handler, svc, _ := setupOutfitMockTest(t)
	svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, assert.AnError)
	req := authedRequest(t, http.MethodGet, "/outfits/new/picker?slot=Tops", nil, uuid.Must(uuid.NewV7()))
	w := httptest.NewRecorder()

	handler.ShowBuilderPicker(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.False(t, strings.Contains(w.Body.String(), "data-picker-slot"))
}
