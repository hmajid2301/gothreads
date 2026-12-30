package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitSaveOutfit(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	dbErr := errors.New("db error")

	tests := []struct {
		name     string
		in       service.SaveOutfitInput
		current  string
		wantName string
		saveErr  error
		wantErr  error
	}{
		{name: "saves with the trimmed name", in: service.SaveOutfitInput{ID: id, Name: "  Chinos Friday "}, wantName: "Chinos Friday"},
		{name: "keeps the current name when none is given", in: service.SaveOutfitInput{ID: id}, current: "Grey Tee + Chinos", wantName: "Grey Tee + Chinos"},
		{name: "a missing outfit is not found", in: service.SaveOutfitInput{ID: id, Name: "Gone"}, wantName: "Gone", saveErr: pgx.ErrNoRows, wantErr: service.ErrOutfitNotFound},
		{name: "store failure is wrapped", in: service.SaveOutfitInput{ID: id, Name: "Broken"}, wantName: "Broken", saveErr: dbErr, wantErr: dbErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			if tt.current != "" {
				store.EXPECT().GetOutfit(mock.Anything, id).Return(db.Outfit{ID: id, Name: tt.current}, nil).Once()
			}
			store.EXPECT().SaveOutfit(mock.Anything, db.SaveOutfitParams{ID: id, Name: tt.wantName}).
				Return(db.Outfit{ID: id, Name: tt.wantName, Saved: true}, tt.saveErr).Once()

			got, err := svc.SaveOutfit(t.Context(), tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantName, got.Name)
			assert.False(t, got.Unsaved)
		})
	}
}

func TestUnitRemoveFromSaved(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		unsaveErr error
		exists    *bool
		wantErr   error
	}{
		{name: "an outfit with worn days leaves the saved outfits"},
		{name: "an outfit never worn is refused", unsaveErr: pgx.ErrNoRows, exists: new(true), wantErr: service.ErrOutfitNeverWorn},
		{name: "a missing outfit is not found", unsaveErr: pgx.ErrNoRows, exists: new(false), wantErr: service.ErrOutfitNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			store.EXPECT().UnsaveOutfit(mock.Anything, id).Return(db.Outfit{ID: id}, tt.unsaveErr).Once()
			if tt.exists != nil {
				store.EXPECT().OutfitExists(mock.Anything, id).Return(*tt.exists, nil).Once()
			}

			got, err := svc.RemoveFromSaved(t.Context(), id)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.True(t, got.Unsaved)
		})
	}
}
