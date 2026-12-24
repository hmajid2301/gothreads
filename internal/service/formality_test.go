package service_test

import (
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

const formalityMigration = "../store/db/sqlc/migrations/20261224000005_item_formality_suit.sql"

func TestUnitFormalityVocabulary(t *testing.T) {
	t.Parallel()

	values := make([]string, len(service.Formalities))
	for i, f := range service.Formalities {
		values[i] = f.Value
		assert.NotEmpty(t, f.Label, f.Value)
		assert.Equal(t, f.Label, service.FormalityLabel(f.Value))

		rank, ok := service.FormalityRank(f.Value)
		require.True(t, ok, f.Value)
		assert.Equal(t, i, rank, f.Value)
	}
	assert.Equal(t, []string{"casual", "smart_casual", "smart", "formal"}, values)
	assert.Equal(t, values, migrationCheckValues(t, `formality IN \(([^)]*)\)`))

	_, ok := service.FormalityRank("black_tie")
	assert.False(t, ok)
}

func TestUnitParseFormality(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw    string
		want   string
		wantOK bool
	}{
		{raw: "casual", want: "casual", wantOK: true},
		{raw: "smart_casual", want: "smart_casual", wantOK: true},
		{raw: "Smart casual", want: "smart_casual", wantOK: true},
		{raw: "Smart-casual", want: "smart_casual", wantOK: true},
		{raw: "smart casual", want: "smart_casual", wantOK: true},
		{raw: "  FORMAL ", want: "formal", wantOK: true},
		{raw: "Smart", want: "smart", wantOK: true},
		{raw: "black tie"},
		{raw: ""},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()

			got, ok := service.ParseFormality(tt.raw)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitOuterwearTypes(t *testing.T) {
	t.Parallel()

	assert.Contains(t, service.OuterwearTypes, "Suit")
	assert.Equal(t, service.OuterwearTypes, migrationCheckValues(t, `outerwear_type IN \(([^)]*)\)`))
	assert.NotContains(t, service.OutdoorOuterwearTypes, "Suit")
}

func TestUnitIsSuit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want bool
	}{
		{name: "suit on outerwear", item: service.Item{Category: "Outerwear", OuterwearType: "Suit"}, want: true},
		{name: "stale suit type on bottoms", item: service.Item{Category: "Bottoms", OuterwearType: "Suit"}},
		{name: "blazer", item: service.Item{Category: "Outerwear", OuterwearType: "Blazer"}},
		{name: "no type", item: service.Item{Category: "Outerwear"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.IsSuit(tt.item))
		})
	}
}

func TestUnitItemService_SuggestFormality(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	item := db.Item{ID: itemID, Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: itemPtr("Suit"), Brand: itemPtr("Suitsupply")}

	tests := []struct {
		name    string
		getErr  error
		reply   map[string]string
		aiErr   error
		want    string
		wantErr error
	}{
		{name: "returns the suggestion", reply: map[string]string{itemID.String(): "smart"}, want: "smart"},
		{name: "missing item", getErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
		{name: "ai error", aiErr: assert.AnError, wantErr: service.ErrFormalityUnavailable},
		{name: "empty answer", reply: map[string]string{}, wantErr: service.ErrFormalityUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			suggester := mocks.NewMockFormalitySuggester(t)
			svc := service.NewItemService(service.NewItemServiceInput{
				Logger: slog.New(slog.DiscardHandler), Queries: store, AI: service.ItemAI{Formality: suggester},
			})
			if tt.getErr != nil {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, tt.getErr)
			} else {
				expectItemWithPhotos(store, item, nil)
				suggester.EXPECT().SuggestFormality(mock.Anything, []ai.FormalityItem{{
					ID: itemID.String(), Name: "Navy Check Suit", Category: "Outerwear", Type: "Suit", Brand: "Suitsupply",
				}}).Return(tt.reply, tt.aiErr)
			}

			got, err := svc.SuggestFormality(t.Context(), itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_UpdateItemFormality(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		formality string
		want      *string
		wantErr   error
	}{
		{name: "saves a value", formality: "smart_casual", want: itemPtr("smart_casual")},
		{name: "blank clears it", formality: ""},
		{name: "invalid value", formality: "black_tie", wantErr: service.ErrInvalidFormality},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			if tt.wantErr == nil {
				store.EXPECT().UpdateItem(mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
					return assert.ObjectsAreEqual(tt.want, p.Formality)
				})).Return(db.Item{ID: itemID, Formality: tt.want}, nil)
			}

			got, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", Formality: tt.formality})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.formality, got.Formality)
		})
	}
}

func TestUnitItemService_CreateItemFormality(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	store := mocks.NewMockItemQueries(t)
	svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})

	_, err := svc.CreateItem(t.Context(), userID, service.CreateItemInput{Name: "Tee", Category: "Tops", Formality: "gym"})

	require.ErrorIs(t, err, service.ErrInvalidFormality)
}

func TestUnitItemService_SetItemFormality(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		formality string
		param     *string
		callsDB   bool
		dbErr     error
		want      string
		wantErr   error
	}{
		{name: "sets a value from its label", formality: "Formal", param: itemPtr("formal"), callsDB: true, want: "formal"},
		{name: "clears", formality: "", callsDB: true},
		{name: "invalid value", formality: "loud", wantErr: service.ErrInvalidFormality},
		{name: "missing item", formality: "smart", param: itemPtr("smart"), callsDB: true, dbErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			if tt.callsDB {
				store.EXPECT().SetItemFormality(mock.Anything, db.SetItemFormalityParams{ID: itemID, Formality: tt.param}).
					Return(db.Item{ID: itemID, Formality: tt.param}, tt.dbErr)
			}

			got, err := svc.SetItemFormality(t.Context(), itemID, tt.formality)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Formality)
		})
	}
}

func migrationCheckValues(t *testing.T, pattern string) []string {
	t.Helper()

	raw, err := os.ReadFile(formalityMigration)
	require.NoError(t, err)
	up, _, ok := strings.Cut(string(raw), "-- +goose Down")
	require.True(t, ok)
	match := regexp.MustCompile(pattern).FindStringSubmatch(up)
	require.Len(t, match, 2, pattern)
	var values []string
	for _, v := range strings.Split(match[1], ",") {
		values = append(values, strings.Trim(strings.TrimSpace(v), "'"))
	}
	return values
}
