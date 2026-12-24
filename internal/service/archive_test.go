package service_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitArchiveVocabulary(t *testing.T) {
	t.Parallel()

	migration, err := os.ReadFile("../store/db/sqlc/migrations/20261224000002_add_item_archive_reasons.sql")
	require.NoError(t, err)

	tests := []struct {
		name    string
		column  string
		options []service.ArchiveOption
		label   func(string) string
	}{
		{name: "destinations", column: "archive_destination", options: service.ArchiveDestinations, label: service.ArchiveDestinationLabel},
		{name: "whys", column: "archive_why", options: service.ArchiveWhys, label: service.ArchiveWhyLabel},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			values := make([]string, len(tt.options))
			for i, o := range tt.options {
				values[i] = o.Value
				assert.NotEmpty(t, o.Label, o.Value)
				assert.Equal(t, o.Label, tt.label(o.Value))
				assert.Equal(t, o.Value == "sold" || o.Value == "returned", service.ArchiveTakesAmount(o.Value), o.Value)
			}

			assert.Equal(t, values, checkValues(t, string(migration), tt.column))
		})
	}
}

func TestUnitParseMoney(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		amount   string
		currency string
		want     *service.Money
		wantErr  bool
	}{
		{name: "decimal", amount: "79.99", currency: "GBP", want: &service.Money{Minor: 7999, Currency: "GBP"}},
		{name: "one decimal", amount: "5.5", currency: "EUR", want: &service.Money{Minor: 550, Currency: "EUR"}},
		{name: "whole", amount: "12", currency: "USD", want: &service.Money{Minor: 1200, Currency: "USD"}},
		{name: "empty", amount: "", currency: "GBP"},
		{name: "three decimals", amount: "1.999", currency: "GBP", wantErr: true},
		{name: "negative", amount: "-5", currency: "GBP", wantErr: true},
		{name: "not a number", amount: "abc", currency: "GBP", wantErr: true},
		{name: "missing whole", amount: ".5", currency: "GBP", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := service.ParseMoney(tt.amount, tt.currency)

			if tt.wantErr {
				require.ErrorIs(t, err, service.ErrInvalidMoney)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_SetItemArchived(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := archiveToday
	tomorrow := today.AddDate(0, 0, 1)
	later := today.AddDate(0, 0, 2)
	acquired := today.AddDate(-1, 0, 0)
	beforeAcquired := acquired.AddDate(0, 0, -1)
	sold := &service.Money{Minor: 3500, Currency: "GBP"}
	active := db.Item{ID: itemID, AcquiredOn: pgtype.Date{Time: acquired, Valid: true}, CreatedAt: pgtype.Timestamptz{Time: today, Valid: true}}
	noAcquired := db.Item{ID: itemID, CreatedAt: pgtype.Timestamptz{Time: acquired, Valid: true}}

	tests := []struct {
		name       string
		row        db.Item
		getErr     error
		input      service.SetItemArchivedInput
		wantParams *db.SetItemArchivedParams
		wantErr    error
	}{
		{
			name:  "nil left on defaults to today",
			row:   active,
			input: service.SetItemArchivedInput{ItemID: itemID, Archived: true, Note: "sold on Vinted"},
			wantParams: &db.SetItemArchivedParams{
				ID: itemID, Archived: true, Note: itemPtr("sold on Vinted"), LeftOn: pgtype.Date{Time: today, Valid: true},
			},
		},
		{
			name: "full details",
			row:  active,
			input: service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{
				Destination: "sold", Why: "doesnt_fit", Amount: sold, LeftOn: &tomorrow,
			}},
			wantParams: &db.SetItemArchivedParams{
				ID: itemID, Archived: true, Destination: itemPtr("sold"), Why: itemPtr("doesnt_fit"),
				AmountMinor: itemPtr(int64(3500)), Currency: itemPtr("GBP"), LeftOn: pgtype.Date{Time: tomorrow, Valid: true},
			},
		},
		{
			name:    "left on after tomorrow",
			row:     active,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{LeftOn: &later}},
			wantErr: service.ErrLeftOnInFuture,
		},
		{
			name:    "left on before acquired",
			row:     active,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{LeftOn: &beforeAcquired}},
			wantErr: service.ErrLeftOnBeforeAcquired,
		},
		{
			name:    "left on before created without acquired",
			row:     noAcquired,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{LeftOn: &beforeAcquired}},
			wantErr: service.ErrLeftOnBeforeAcquired,
		},
		{
			name:    "amount on donated",
			row:     active,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{Destination: "donated", Amount: sold}},
			wantErr: service.ErrArchiveAmountNotAllowed,
		},
		{
			name:    "unknown destination",
			row:     active,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true, Details: service.ArchiveDetails{Destination: "eaten"}},
			wantErr: service.ErrInvalidArchiveDetails,
		},
		{
			name:    "not found",
			getErr:  pgx.ErrNoRows,
			input:   service.SetItemArchivedInput{ItemID: itemID, Archived: true},
			wantErr: service.ErrItemNotFound,
		},
		{
			name:       "unarchive clears everything",
			input:      service.SetItemArchivedInput{ItemID: itemID, Note: "ignored", Details: service.ArchiveDetails{Destination: "sold"}},
			wantParams: &db.SetItemArchivedParams{ID: itemID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			svc, queries := newArchiveService(t)
			if tt.input.Archived {
				queries.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{Item: tt.row}, tt.getErr)
			}
			if tt.wantParams != nil {
				queries.EXPECT().SetItemArchived(ctx, *tt.wantParams).Return(db.Item{ID: itemID, ArchivedNote: tt.wantParams.Note}, nil)
			}

			got, err := svc.SetItemArchived(ctx, tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, itemID, got.ID)
			assert.Equal(t, rowValue(tt.wantParams.Note), got.ArchivedNote)
		})
	}
}

func TestUnitItemService_UpdateArchiveDetails(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := archiveToday
	leftOn := today.AddDate(0, 0, -10)
	acquired := today.AddDate(0, -2, 0)
	afterLeft := leftOn.AddDate(0, 0, 5)
	archived := db.Item{
		ID: itemID, ArchivedAt: pgtype.Timestamptz{Time: leftOn, Valid: true}, ArchivedNote: itemPtr("Vinted"),
		ArchiveDestination: itemPtr("sold"), ArchiveWhy: itemPtr("doesnt_fit"), ArchiveAmountMinor: itemPtr(int64(3500)), ArchiveCurrency: itemPtr("EUR"),
		LeftOn: pgtype.Date{Time: leftOn, Valid: true}, AcquiredOn: pgtype.Date{Time: acquired, Valid: true},
		PriceMinor: itemPtr(int64(9000)), Currency: itemPtr("GBP"),
	}
	badDate := archived
	badDate.AcquiredOn = pgtype.Date{Time: afterLeft, Valid: true}
	unpriced := db.Item{ID: itemID, CreatedAt: pgtype.Timestamptz{Time: acquired, Valid: true}}
	priced := unpriced
	priced.PriceMinor, priced.Currency = itemPtr(int64(9000)), itemPtr("GBP")
	keepLeft := pgtype.Date{Time: leftOn, Valid: true}

	tests := []struct {
		name       string
		row        db.Item
		input      service.UpdateArchiveDetailsInput
		wantParams *db.SetItemArchivedParams
		wantErr    error
	}{
		{
			name:  "patch keeps omitted fields",
			row:   archived,
			input: service.UpdateArchiveDetailsInput{Why: itemPtr("upgraded")},
			wantParams: &db.SetItemArchivedParams{
				Note: itemPtr("Vinted"), Destination: itemPtr("sold"), Why: itemPtr("upgraded"),
				AmountMinor: itemPtr(int64(3500)), Currency: itemPtr("EUR"), LeftOn: keepLeft,
			},
		},
		{
			name:  "empty string clears a field",
			row:   archived,
			input: service.UpdateArchiveDetailsInput{Why: itemPtr(""), Note: itemPtr("")},
			wantParams: &db.SetItemArchivedParams{
				Destination: itemPtr("sold"), AmountMinor: itemPtr(int64(3500)), Currency: itemPtr("EUR"), LeftOn: keepLeft,
			},
		},
		{
			name:       "donated drops the amount",
			row:        archived,
			input:      service.UpdateArchiveDetailsInput{Destination: itemPtr("donated")},
			wantParams: &db.SetItemArchivedParams{Note: itemPtr("Vinted"), Destination: itemPtr("donated"), Why: itemPtr("doesnt_fit"), LeftOn: keepLeft},
		},
		{
			name:    "empty left on is rejected",
			row:     archived,
			input:   service.UpdateArchiveDetailsInput{LeftOn: itemPtr("")},
			wantErr: service.ErrInvalidArchiveDetails,
		},
		{
			name:       "active item gets archived",
			row:        unpriced,
			input:      service.UpdateArchiveDetailsInput{Destination: itemPtr("lost")},
			wantParams: &db.SetItemArchivedParams{Destination: itemPtr("lost"), LeftOn: pgtype.Date{Time: today, Valid: true}},
		},
		{
			name:  "amount uses the stored archive currency",
			row:   archived,
			input: service.UpdateArchiveDetailsInput{Amount: itemPtr("40")},
			wantParams: &db.SetItemArchivedParams{
				Note: itemPtr("Vinted"), Destination: itemPtr("sold"), Why: itemPtr("doesnt_fit"),
				AmountMinor: itemPtr(int64(4000)), Currency: itemPtr("EUR"), LeftOn: keepLeft,
			},
		},
		{
			name:  "amount falls back to the price currency",
			row:   priced,
			input: service.UpdateArchiveDetailsInput{Destination: itemPtr("returned"), Amount: itemPtr("90.00")},
			wantParams: &db.SetItemArchivedParams{
				Destination: itemPtr("returned"), AmountMinor: itemPtr(int64(9000)), Currency: itemPtr("GBP"), LeftOn: pgtype.Date{Time: today, Valid: true},
			},
		},
		{
			name:    "amount without any currency",
			row:     unpriced,
			input:   service.UpdateArchiveDetailsInput{Destination: itemPtr("sold"), Amount: itemPtr("10")},
			wantErr: service.ErrInvalidArchiveDetails,
		},
		{
			name:    "amount on a destination without one",
			row:     unpriced,
			input:   service.UpdateArchiveDetailsInput{Destination: itemPtr("lost"), Amount: itemPtr("10"), Currency: itemPtr("GBP")},
			wantErr: service.ErrArchiveAmountNotAllowed,
		},
		{
			name:  "unchanged bad left on still saves",
			row:   badDate,
			input: service.UpdateArchiveDetailsInput{Why: itemPtr("damaged")},
			wantParams: &db.SetItemArchivedParams{
				Note: itemPtr("Vinted"), Destination: itemPtr("sold"), Why: itemPtr("damaged"),
				AmountMinor: itemPtr(int64(3500)), Currency: itemPtr("EUR"), LeftOn: keepLeft,
			},
		},
		{
			name:    "changed bad left on is rejected",
			row:     badDate,
			input:   service.UpdateArchiveDetailsInput{LeftOn: itemPtr(leftOn.AddDate(0, 0, 1).Format(time.DateOnly))},
			wantErr: service.ErrLeftOnBeforeAcquired,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			svc, queries := newArchiveService(t)
			queries.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{Item: tt.row}, nil)
			if tt.wantParams != nil {
				want := *tt.wantParams
				want.ID, want.Archived = itemID, true
				queries.EXPECT().SetItemArchived(ctx, want).Return(db.Item{ID: itemID}, nil)
			}
			tt.input.ItemID = itemID

			_, err := svc.UpdateArchiveDetails(ctx, tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_UpdateItem(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	leftOn := archiveToday.AddDate(0, 0, -10)
	archived := db.Item{ID: itemID, ArchivedAt: pgtype.Timestamptz{Time: leftOn, Valid: true}, LeftOn: pgtype.Date{Time: leftOn, Valid: true}}
	after := leftOn.AddDate(0, 0, 1)

	tests := []struct {
		name    string
		row     db.Item
		wantErr error
	}{
		{name: "archived item acquired after it left", row: archived, wantErr: service.ErrAcquiredAfterLeftOn},
		{name: "active item is unaffected", row: db.Item{ID: itemID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			svc, queries := newArchiveService(t)
			queries.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{Item: tt.row}, nil)
			if tt.wantErr == nil {
				queries.EXPECT().UpdateItem(ctx, mock.Anything).Return(db.Item{ID: itemID}, nil)
			}

			_, err := svc.UpdateItem(ctx, itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", AcquiredOn: &after})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_CountArchivedByDestination(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	svc, queries := newArchiveService(t)
	queries.EXPECT().CountArchivedByDestination(ctx).Return([]db.CountArchivedByDestinationRow{{Destination: "sold", Count: 2}, {Destination: "none", Count: 1}}, nil)

	got, err := svc.CountArchivedByDestination(ctx)

	require.NoError(t, err)
	assert.Equal(t, map[string]int{"sold": 2, "none": 1}, got)
}

var archiveToday = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

func newArchiveService(t *testing.T) (*service.ItemService, *mocks.MockItemQueries) {
	t.Helper()

	queries := mocks.NewMockItemQueries(t)
	svc := service.NewItemService(service.NewItemServiceInput{
		Queries: queries,
		Now:     func() time.Time { return archiveToday.Add(9 * time.Hour) },
	})
	return svc, queries
}

func checkValues(t *testing.T, migration, column string) []string {
	t.Helper()

	match := regexp.MustCompile(column + ` text CHECK \(` + column + ` IN \(([^)]*)\)\)`).FindStringSubmatch(migration)
	require.Len(t, match, 2, column)
	var values []string
	for _, v := range strings.Split(match[1], ",") {
		values = append(values, strings.Trim(strings.TrimSpace(v), "'"))
	}
	return values
}

func rowValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
