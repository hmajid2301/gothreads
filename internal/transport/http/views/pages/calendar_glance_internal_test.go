package pages

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitSignaturePieces(t *testing.T) {
	t.Parallel()

	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	coat := glanceItem("Coat")
	tee := glanceItem("Tee")
	shirt := glanceItem("Shirt")
	jeans := glanceItem("Jeans")
	boots := glanceItem("Boots")
	worn := func(d int, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{Day: month.AddDate(0, 0, d-1), Status: service.OutfitDayWorn, Items: items}
	}
	planned := func(d int, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{Day: month.AddDate(0, 0, d-1), Status: service.OutfitDayPlanned, Items: items}
	}

	tests := []struct {
		name string
		days []service.OutfitDay
		want map[string]string
	}{
		{name: "no days", days: nil, want: map[string]string{}},
		{
			name: "a coat worn every day gives way to the rarer piece",
			days: []service.OutfitDay{worn(1, coat, tee, jeans), worn(2, coat, shirt, jeans), worn(3, coat, tee, jeans)},
			want: map[string]string{"2026-12-01": "Tee", "2026-12-02": "Shirt", "2026-12-03": "Tee"},
		},
		{
			name: "planned days count as well as worn ones",
			days: []service.OutfitDay{worn(1, tee, boots), planned(30, tee, jeans)},
			want: map[string]string{"2026-12-01": "Boots", "2026-12-30": "Jeans"},
		},
		{
			name: "a tie keeps the first piece in outfit order",
			days: []service.OutfitDay{worn(4, coat, tee)},
			want: map[string]string{"2026-12-04": "Coat"},
		},
		{
			name: "two outfits on one day count the day once and pick from both",
			days: []service.OutfitDay{worn(5, coat, tee), worn(5, coat, shirt), worn(6, coat, tee), worn(7, coat, jeans)},
			want: map[string]string{"2026-12-05": "Shirt", "2026-12-06": "Tee", "2026-12-07": "Jeans"},
		},
		{
			name: "days outside the month get a piece but don't count towards it",
			days: []service.OutfitDay{worn(1, tee, jeans), worn(2, tee, jeans), worn(0, jeans, boots), worn(-1, jeans, boots)},
			want: map[string]string{"2026-12-01": "Tee", "2026-12-02": "Tee", "2026-11-30": "Boots", "2026-11-29": "Boots"},
		},
		{name: "an entry with no pieces has no signature", days: []service.OutfitDay{worn(7)}, want: map[string]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := map[string]string{}
			for day, item := range signaturePieces(tt.days, month) {
				got[day] = item.Name
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitMonthGlance(t *testing.T) {
	t.Parallel()

	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	tee := glanceItem("Tee")

	tests := []struct {
		name        string
		in          glanceInput
		wantWeeks   int
		wantOpen    int
		wantCurrent int
		wantHrefs   []string
		wantLabels  []string
	}{
		{
			name:        "december opens on the week with today in it",
			in:          glanceInput{Month: month, Open: day(12, 28), Today: day(12, 29)},
			wantWeeks:   5,
			wantOpen:    4,
			wantCurrent: 4,
			wantHrefs: []string{
				"/calendar?view=week&date=2026-12-01", "/calendar?view=week&date=2026-12-07", "/calendar?view=week&date=2026-12-14",
				"/calendar?view=week&date=2026-12-21", "/calendar?view=week&date=2026-12-28",
			},
			wantLabels: []string{"30 Nov – 6 Dec", "7 Dec – 13 Dec", "14 Dec – 20 Dec", "21 Dec – 27 Dec", "This week"},
		},
		{
			name:        "an earlier week is open while today stays marked",
			in:          glanceInput{Month: month, Open: day(12, 7), Today: day(12, 29)},
			wantWeeks:   5,
			wantOpen:    1,
			wantCurrent: 4,
			wantLabels:  []string{"30 Nov – 6 Dec", "7 Dec – 13 Dec", "14 Dec – 20 Dec", "21 Dec – 27 Dec", "This week"},
		},
		{
			name:        "a month away from today has no current week",
			in:          glanceInput{Month: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), Open: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), Today: day(12, 29)},
			wantWeeks:   4,
			wantOpen:    0,
			wantCurrent: -1,
			wantLabels:  []string{"1 Feb – 7 Feb", "8 Feb – 14 Feb", "15 Feb – 21 Feb", "22 Feb – 28 Feb"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.in.Days = []service.OutfitDay{{Day: day(12, 2), Status: service.OutfitDayPlanned, Items: []service.Item{tee}}}
			weeks := monthGlance(tt.in)

			assert.Len(t, weeks, tt.wantWeeks)
			open, current := -1, -1
			var hrefs, labels []string
			for i, w := range weeks {
				assert.Len(t, w.Days, 7)
				if w.Open {
					open = i
				}
				if w.Current {
					current = i
				}
				hrefs = append(hrefs, w.Href)
				labels = append(labels, w.Label)
			}
			assert.Equal(t, tt.wantOpen, open)
			assert.Equal(t, tt.wantCurrent, current)
			if tt.wantHrefs != nil {
				assert.Equal(t, tt.wantHrefs, hrefs)
			}
			assert.Equal(t, tt.wantLabels, labels)
		})
	}
}

func TestUnitMonthGlanceDays(t *testing.T) {
	t.Parallel()

	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tee := glanceItem("Tee")
	weeks := monthGlance(glanceInput{Month: month, Open: month, Today: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Days: []service.OutfitDay{
		{Day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn, Items: []service.Item{tee}},
		{Day: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned, Items: []service.Item{tee}},
		{Day: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned, Items: []service.Item{tee}},
		{Day: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned, Items: []service.Item{tee}},
		{Day: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn, Items: []service.Item{tee}},
	}})

	tests := []struct {
		name        string
		index       int
		wantPiece   bool
		wantPlanned bool
		wantInMonth bool
		wantToday   bool
	}{
		{name: "the day before the month is plain", index: 0, wantInMonth: false},
		{name: "a worn day shows its piece", index: 1, wantPiece: true, wantInMonth: true},
		{name: "an empty day is plain", index: 2, wantInMonth: true},
		{name: "today is marked", index: 3, wantInMonth: true, wantToday: true},
		{name: "a planned day is planned", index: 4, wantPiece: true, wantPlanned: true, wantInMonth: true},
		{name: "a day with a worn entry isn't planned", index: 5, wantPiece: true, wantInMonth: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := weeks[0].Days[tt.index]

			assert.Equal(t, tt.wantPiece, d.Piece != nil)
			assert.Equal(t, tt.wantPlanned, d.Planned)
			assert.Equal(t, tt.wantInMonth, d.InMonth)
			assert.Equal(t, tt.wantToday, d.Today)
		})
	}
}

func glanceItem(name string) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name}
}
