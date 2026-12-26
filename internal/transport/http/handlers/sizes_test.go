package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSizesHandler_Show(t *testing.T) {
	t.Parallel()

	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	page := service.SizesPage{
		Units:        service.UnitsMetric,
		Measurements: []service.Measurement{{Kind: service.MeasureHeight, Value: 1780, UpdatedAt: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}},
		Rows:         []service.SizeRow{{Key: "shoes", Label: "Shoes", Noun: "pairs of shoes", Category: "Shoes", System: service.SizeUK, Saved: &uk9}},
	}

	tests := []struct {
		name       string
		page       service.SizesPage
		err        error
		wantStatus int
		wantInBody []string
	}{
		{
			name:       "renders sizes first then measurements",
			page:       page,
			wantStatus: http.StatusOK,
			wantInBody: []string{"What you usually take", "UK 9 ≈ EU 43 ≈ US 10", "Body measurements"},
		},
		{name: "service error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupSizesTest(t)
			svc.EXPECT().Page(mock.Anything).Return(tt.page, tt.err)

			w := httptest.NewRecorder()
			handler.Show(w, authedRequest(t, http.MethodGet, "/sizes", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSizesHandler_SetUnits(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	page := service.SizesPage{
		Units:        service.UnitsImperial,
		Measurements: []service.Measurement{{Kind: service.MeasureHeight, Value: 1778}},
	}

	tests := []struct {
		name       string
		body       string
		setup      func(*mocks.MockSizesService, *mocks.MockUnitsSetter)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "re-renders measurements in new units",
			body: `{"units":"imperial"}`,
			setup: func(s *mocks.MockSizesService, u *mocks.MockUnitsSetter) {
				u.EXPECT().SetUnits(mock.Anything, userID, service.UnitsImperial).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(page, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="sizes-measurements"`, `value="70"`, `id="sizes-units" hx-swap-oob="true"`, "Units updated"},
		},
		{
			name:       "unknown units",
			body:       `{"units":"stone"}`,
			setup:      func(*mocks.MockSizesService, *mocks.MockUnitsSetter) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"units must be one of"},
		},
		{
			name: "store error",
			body: `{"units":"metric"}`,
			setup: func(_ *mocks.MockSizesService, u *mocks.MockUnitsSetter) {
				u.EXPECT().SetUnits(mock.Anything, userID, service.UnitsMetric).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, units := setupSizesTest(t)
			tt.setup(svc, units)

			w := httptest.NewRecorder()
			handler.SetUnits(w, authedRequest(t, http.MethodPut, "/sizes/units", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSizesHandler_SetMeasurements(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	saved := service.SizesPage{Measurements: []service.Measurement{{Kind: service.MeasureChest, Value: 1000}, {Kind: service.MeasureNeck, Value: 400}}}

	tests := []struct {
		name       string
		body       string
		setup      func(*mocks.MockSizesService)
		wantStatus int
		wantInBody []string
		wantNot    []string
	}{
		{
			name: "saves one field and updates its group progress",
			body: `{"kind":"chest","value":"100"}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SetMeasurements(mock.Anything, service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureChest: "100"}}).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Saved", `id="measure-progress-upper" hx-swap-oob="true"`, "2 of 4"},
			wantNot:    []string{`id="sizes-measurements"`, "toast-container"},
		},
		{
			name: "parses in the units the form was rendered with",
			body: `{"kind":"chest","value":"40","units":"imperial"}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SetMeasurements(mock.Anything, service.SetMeasurementsInput{UserID: userID, Units: service.UnitsImperial, Values: map[service.MeasurementKind]string{service.MeasureChest: "40"}}).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Saved"},
		},
		{
			name:       "unknown units",
			body:       `{"kind":"chest","value":"40","units":"furlongs"}`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "empty value clears the field",
			body: `{"kind":"waist","value":""}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SetMeasurements(mock.Anything, service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureWaist: ""}}).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Saved", `id="measure-progress-lower" hx-swap-oob="true"`, "0 of 3"},
		},
		{
			name: "service names the invalid field",
			body: `{"kind":"chest","value":"abc"}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SetMeasurements(mock.Anything, service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureChest: "abc"}}).
					Return(service.MeasurementError{Kind: service.MeasureChest})
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Check chest: enter a number above 0"},
		},
		{
			name:       "unknown kind",
			body:       `{"kind":"bicep","value":"30"}`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"kind must be one of"},
		},
		{
			name:       "value too long",
			body:       `{"kind":"chest","value":"12345678901"}`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid json",
			body:       `{`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "store error",
			body: `{"kind":"chest","value":"90"}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SetMeasurements(mock.Anything, service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureChest: "90"}}).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupSizesTest(t)
			tt.setup(svc)

			w := httptest.NewRecorder()
			handler.SetMeasurements(w, authedRequest(t, http.MethodPut, "/sizes/measurements", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSizesHandler_SaveMySize(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	uk9 := service.Size{System: service.SizeUK, Value: "9"}

	tests := []struct {
		name       string
		body       string
		setup      func(*mocks.MockSizesService)
		wantStatus   int
		wantInBody   []string
		wantNot      []string
		wantRetarget string
	}{
		{
			name: "saves and re-renders only its row",
			body: `{"category":"Shoes","system":"uk","value":"9","brand":" Nike "}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SaveMySize(mock.Anything, userID, service.MySize{Category: "Shoes", Brand: "Nike", Size: uk9}).Return(service.MySize{}, nil)
				s.EXPECT().Page(mock.Anything).Return(service.SizesPage{Rows: []service.SizeRow{{
					Key: "shoes", Label: "Shoes", Category: "Shoes", System: service.SizeUK,
					Exceptions: []service.MySize{{ID: uuid.Must(uuid.NewV7()), Category: "Shoes", Brand: "Nike", Size: uk9}},
				}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="size-row-shoes"`, "Nike: 9", `id="size-row-shoes-saved"`},
			wantNot:    []string{`id="sizes-mine"`, "toast-container"},
		},
		{
			name: "size outside the rows re-renders the section",
			body: `{"category":"Accessories","system":"one_size","value":"One size"}`,
			setup: func(s *mocks.MockSizesService) {
				oneSize := service.Size{System: service.SizeOneSize, Value: "One size"}
				s.EXPECT().SaveMySize(mock.Anything, userID, service.MySize{Category: "Accessories", Size: oneSize}).Return(service.MySize{}, nil)
				s.EXPECT().Page(mock.Anything).Return(service.SizesPage{Other: []service.MySize{{ID: uuid.Must(uuid.NewV7()), Category: "Accessories", Size: oneSize}}}, nil)
			},
			wantStatus:   http.StatusOK,
			wantInBody:   []string{`id="sizes-mine"`, "Accessories · One size"},
			wantRetarget: "#sizes-mine",
		},
		{
			name: "system not allowed for category",
			body: `{"category":"Shoes","system":"letter","value":"M","brand":""}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SaveMySize(mock.Anything, userID, service.MySize{Category: "Shoes", Size: service.Size{System: service.SizeLetter, Value: "M"}}).
					Return(service.MySize{}, service.SizeSystemError{Category: "Shoes", System: service.SizeLetter})
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Size system Letter isn&#39;t used for Shoes"},
		},
		{
			name:       "unknown category",
			body:       `{"category":"Hats","system":"uk","value":"9"}`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "missing value",
			body:       `{"category":"Shoes","system":"uk","value":""}`,
			setup:      func(*mocks.MockSizesService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "store error",
			body: `{"category":"Shoes","system":"uk","value":"9"}`,
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().SaveMySize(mock.Anything, userID, service.MySize{Category: "Shoes", Size: uk9}).Return(service.MySize{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupSizesTest(t)
			tt.setup(svc)

			w := httptest.NewRecorder()
			handler.SaveMySize(w, authedRequest(t, http.MethodPost, "/sizes/mine", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSizesHandler_DeleteMySize(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		id           string
		row          string
		setup        func(*mocks.MockSizesService)
		wantStatus   int
		wantInBody   []string
		wantRetarget string
	}{
		{
			name: "deletes a brand exception and re-renders its row",
			id:   id.String(),
			row:  "shoes",
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().DeleteMySize(mock.Anything, id).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(service.SizesPage{Rows: []service.SizeRow{{Key: "shoes", Label: "Shoes", Category: "Shoes", System: service.SizeUK}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="size-row-shoes"`, "Size removed"},
		},
		{
			name: "deletes another size and re-renders the section",
			id:   id.String(),
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().DeleteMySize(mock.Anything, id).Return(nil)
				s.EXPECT().Page(mock.Anything).Return(service.SizesPage{}, nil)
			},
			wantStatus:   http.StatusOK,
			wantInBody:   []string{`id="sizes-mine"`, "Size removed"},
			wantRetarget: "#sizes-mine",
		},
		{name: "invalid id", id: "nope", setup: func(*mocks.MockSizesService) {}, wantStatus: http.StatusBadRequest},
		{
			name: "not found",
			id:   id.String(),
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().DeleteMySize(mock.Anything, id).Return(service.ErrNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "store error",
			id:   id.String(),
			setup: func(s *mocks.MockSizesService) {
				s.EXPECT().DeleteMySize(mock.Anything, id).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupSizesTest(t)
			tt.setup(svc)

			req := authedRequest(t, http.MethodDelete, fmt.Sprintf("/sizes/mine/%s?row=%s", tt.id, tt.row), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.id)
			w := httptest.NewRecorder()
			handler.DeleteMySize(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func setupSizesTest(t *testing.T) (*handlers.SizesHandler, *mocks.MockSizesService, *mocks.MockUnitsSetter) {
	t.Helper()

	svc := mocks.NewMockSizesService(t)
	units := mocks.NewMockUnitsSetter(t)
	handler := handlers.NewSizesHandler(handlers.NewSizesHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sizes:    svc,
		Units:    units,
		Validate: httptransport.NewRequestValidator(),
	})
	return handler, svc, units
}
