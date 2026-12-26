package service_test

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitTasteService_Record(t *testing.T) {
	t.Parallel()

	itemID, outfitID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	swapOut := service.TasteSignal{Kind: service.TasteSwapOut, ItemID: itemID, OutfitID: outfitID, Weight: 1}
	rating := service.TasteSignal{Kind: service.TasteRating, OutfitID: outfitID, Weight: -5}
	boom := errors.New("boom")

	tests := []struct {
		name     string
		signals  []service.TasteSignal
		stored   []service.TasteSignal
		storeErr error
		wantLog  string
	}{
		{name: "stores valid signals", signals: []service.TasteSignal{swapOut, rating}, stored: []service.TasteSignal{swapOut, rating}},
		{name: "nothing to record skips the store", signals: nil},
		{
			name:    "drops unknown kinds",
			signals: []service.TasteSignal{{Kind: "like", Weight: 1}, swapOut},
			stored:  []service.TasteSignal{swapOut},
			wantLog: "dropped invalid taste signal",
		},
		{
			name:    "drops weights outside -10..10",
			signals: []service.TasteSignal{{Kind: service.TasteRating, OutfitID: outfitID, Weight: 11}},
			wantLog: "dropped invalid taste signal",
		},
		{
			name:     "store failure is logged, not returned",
			signals:  []service.TasteSignal{swapOut},
			stored:   []service.TasteSignal{swapOut},
			storeErr: boom,
			wantLog:  "failed to record taste signals",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockTasteStore(t)
			if tt.stored != nil {
				store.EXPECT().InsertTasteSignals(mock.Anything, tt.stored).Return(tt.storeErr)
			}
			var logs bytes.Buffer
			svc := service.NewTasteService(store, slog.New(slog.NewTextHandler(&logs, nil)))

			svc.Record(t.Context(), tt.signals...)

			if tt.wantLog == "" {
				assert.Empty(t, logs.String())
				return
			}
			assert.Contains(t, logs.String(), "level=WARN")
			assert.Contains(t, logs.String(), tt.wantLog)
		})
	}
}

func TestUnitTasteService_Prune(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	tests := []struct {
		name     string
		pruned   int64
		storeErr error
	}{
		{name: "returns the pruned count", pruned: 3},
		{name: "wraps store errors", storeErr: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockTasteStore(t)
			store.EXPECT().PruneTasteSignals(mock.Anything).Return(tt.pruned, tt.storeErr)
			svc := service.NewTasteService(store, slog.New(slog.DiscardHandler))

			got, err := svc.Prune(t.Context())

			if tt.storeErr != nil {
				require.ErrorIs(t, err, boom)
				require.ErrorContains(t, err, "failed to prune taste signals")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.pruned, got)
		})
	}
}
