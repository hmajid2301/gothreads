package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitSettingsService_SetLocation(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	london := service.Location{Name: "London, England, United Kingdom", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"}

	tests := []struct {
		name    string
		setup   func(*mocks.MockSettingsStore, *mocks.MockGeocoder)
		want    service.Location
		wantErr error
		anyErr  bool
	}{
		{
			name: "geocodes trimmed query and saves top match",
			setup: func(s *mocks.MockSettingsStore, g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "London").Return(london, nil)
				s.EXPECT().SetLocation(mock.Anything, userID, &london).Return(nil)
			},
			want: london,
		},
		{
			name: "no match keeps saved location",
			setup: func(_ *mocks.MockSettingsStore, g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "London").Return(service.Location{}, service.ErrLocationNotFound)
			},
			wantErr: service.ErrLocationNotFound,
		},
		{
			name: "geocoder failure",
			setup: func(_ *mocks.MockSettingsStore, g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "London").Return(service.Location{}, assert.AnError)
			},
			anyErr: true,
		},
		{
			name: "store failure",
			setup: func(s *mocks.MockSettingsStore, g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "London").Return(london, nil)
				s.EXPECT().SetLocation(mock.Anything, userID, &london).Return(assert.AnError)
			},
			anyErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			geocoder := mocks.NewMockGeocoder(t)
			tt.setup(store, geocoder)

			got, err := service.NewSettingsService(store, geocoder).SetLocation(t.Context(), userID, "  London ")

			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.anyErr:
				require.Error(t, err)
				assert.NotErrorIs(t, err, service.ErrLocationNotFound)
			default:
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

func TestUnitSettingsService_SetLaundryThresholds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "saves"},
		{name: "store failure", err: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			thresholds := service.LaundryThresholds{Default: 8, ByCategory: map[string]int{"Bottoms": 12}}
			store.EXPECT().SetLaundryThresholds(mock.Anything, thresholds).Return(tt.err)

			err := service.NewSettingsService(store, mocks.NewMockGeocoder(t)).SetLaundryThresholds(t.Context(), thresholds)

			if tt.wantErr {
				require.ErrorIs(t, err, assert.AnError)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitSettingsService_ClearLocation(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	store := mocks.NewMockSettingsStore(t)
	store.EXPECT().SetLocation(mock.Anything, userID, (*service.Location)(nil)).Return(nil)

	require.NoError(t, service.NewSettingsService(store, mocks.NewMockGeocoder(t)).ClearLocation(t.Context(), userID))
}

func TestUnitSettingsService_SetBuilderHideAccessories(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "saves"},
		{name: "store failure", err: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			store := mocks.NewMockSettingsStore(t)
			store.EXPECT().SetBuilderHideAccessories(mock.Anything, userID, false).Return(tt.err)

			err := service.NewSettingsService(store, mocks.NewMockGeocoder(t)).SetBuilderHideAccessories(t.Context(), userID, false)

			if tt.wantErr {
				require.ErrorIs(t, err, assert.AnError)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitSettingsService_HomeSentenceOpen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		open     bool
		err      error
		wantOpen bool
	}{
		{name: "open", open: true, wantOpen: true},
		{name: "closed", open: false, wantOpen: false},
		{name: "store failure falls back to open", err: assert.AnError, wantOpen: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockSettingsStore(t)
			store.EXPECT().HomeSentenceOpen(mock.Anything).Return(tt.open, tt.err)

			open, err := service.NewSettingsService(store, mocks.NewMockGeocoder(t)).HomeSentenceOpen(t.Context())

			assert.Equal(t, tt.wantOpen, open)
			if tt.err != nil {
				require.ErrorIs(t, err, tt.err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitSettingsService_SetHomeSentenceOpen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "saves"},
		{name: "store failure", err: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			store := mocks.NewMockSettingsStore(t)
			store.EXPECT().SetHomeSentenceOpen(mock.Anything, userID, false).Return(tt.err)

			err := service.NewSettingsService(store, mocks.NewMockGeocoder(t)).SetHomeSentenceOpen(t.Context(), userID, false)

			if tt.wantErr {
				require.ErrorIs(t, err, assert.AnError)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitSettingsService_SetMinFit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		level   service.FitLevel
		store   bool
		err     error
		wantErr error
	}{
		{name: "fits well", level: service.FitWell, store: true},
		{name: "any fit", level: service.FitNone, store: true},
		{name: "doesn't fit is not a choice", level: service.FitDoesntFit, wantErr: service.ErrInvalidMinFit},
		{name: "out of range", level: 6, wantErr: service.ErrInvalidMinFit},
		{name: "store failure", level: service.FitWearable, store: true, err: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			store := mocks.NewMockSettingsStore(t)
			if tt.store {
				store.EXPECT().SetMinFit(mock.Anything, userID, tt.level).Return(tt.err)
			}

			err := service.NewSettingsService(store, mocks.NewMockGeocoder(t)).SetMinFit(t.Context(), userID, tt.level)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitSettingsService_MinFit(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockSettingsStore(t)
	store.EXPECT().GetSettings(mock.Anything).Return(service.Settings{MinFit: service.FitWell}, nil).Once()
	store.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, assert.AnError).Once()
	svc := service.NewSettingsService(store, mocks.NewMockGeocoder(t))

	got, err := svc.MinFit(t.Context())
	require.NoError(t, err)
	assert.Equal(t, service.FitWell, got)

	_, err = svc.MinFit(t.Context())
	require.ErrorIs(t, err, assert.AnError)
}
