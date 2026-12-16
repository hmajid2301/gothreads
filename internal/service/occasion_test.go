package service_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitOccasionService_Ensure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		storeName string
		wantErr   error
	}{
		{name: "trims surrounding spaces", input: "  Work ", storeName: "Work"},
		{name: "keeps inner spaces", input: "Friday prayer", storeName: "Friday prayer"},
		{name: "32 runes allowed", input: strings.Repeat("é", 32), storeName: strings.Repeat("é", 32)},
		{name: "empty rejected", input: "", wantErr: service.ErrInvalidOccasionName},
		{name: "blank rejected", input: "   ", wantErr: service.ErrInvalidOccasionName},
		{name: "33 runes rejected", input: strings.Repeat("a", 33), wantErr: service.ErrInvalidOccasionName},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockOccasionStore(t)
			want := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: tt.storeName}
			if tt.wantErr == nil {
				store.EXPECT().EnsureOccasion(mock.Anything, tt.storeName).Return(want, nil)
			}

			got, err := service.NewOccasionService(store).Ensure(t.Context(), tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitOccasionService_Rename(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	boom := errors.New("boom")

	tests := []struct {
		name     string
		input    string
		storeErr error
		wantErr  error
	}{
		{name: "renames trimmed", input: " Office "},
		{name: "not found maps", input: "Office", storeErr: service.ErrNotFound, wantErr: service.ErrOccasionNotFound},
		{name: "exists passes through", input: "Office", storeErr: service.ErrOccasionExists, wantErr: service.ErrOccasionExists},
		{name: "wraps other errors", input: "Office", storeErr: boom, wantErr: boom},
		{name: "blank rejected", input: " ", wantErr: service.ErrInvalidOccasionName},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockOccasionStore(t)
			if tt.input != " " {
				store.EXPECT().RenameOccasion(mock.Anything, id, "Office").Return(service.Occasion{ID: id, Name: "Office"}, tt.storeErr)
			}

			got, err := service.NewOccasionService(store).Rename(t.Context(), id, tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "Office", got.Name)
		})
	}
}

func TestUnitOccasionService_Active(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockOccasionStore(t)
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	old := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Old", Archived: true}
	store.EXPECT().ListOccasions(mock.Anything).Return([]service.Occasion{old, work}, nil)

	got, err := service.NewOccasionService(store).Active(t.Context())

	require.NoError(t, err)
	assert.Equal(t, []service.Occasion{work}, got)
}

func TestUnitOccasionService_Archive(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	store := mocks.NewMockOccasionStore(t)
	store.EXPECT().ArchiveOccasion(mock.Anything, id).Return(service.Occasion{}, service.ErrNotFound)

	_, err := service.NewOccasionService(store).Archive(t.Context(), id)

	require.ErrorIs(t, err, service.ErrOccasionNotFound)
}

func TestUnitTallyOccasions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		events []service.WearEvent
		want   []service.OccasionCount
	}{
		{name: "none", events: []service.WearEvent{{}}, want: []service.OccasionCount{}},
		{
			name: "most first then name",
			events: []service.WearEvent{
				{Occasions: []string{"work", "Date"}},
				{Occasions: []string{"work"}},
				{Occasions: []string{"Brunch"}},
			},
			want: []service.OccasionCount{
				{Occasion: service.Occasion{Name: "work"}, Count: 2},
				{Occasion: service.Occasion{Name: "Brunch"}, Count: 1},
				{Occasion: service.Occasion{Name: "Date"}, Count: 1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.TallyOccasions(tt.events))
		})
	}
}
