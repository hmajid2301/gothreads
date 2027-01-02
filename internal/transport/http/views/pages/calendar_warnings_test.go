package pages_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitDayWarnings(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	washing := service.DayWarning{Kind: service.WarnInWash, Item: service.Item{Name: "White Crew Tee"}}
	repair := service.DayWarning{Kind: service.WarnAtRepair, Item: service.Item{Name: "Desert Boots"}}
	cold := service.DayWarning{Kind: service.WarnCold, Temp: "2°C"}
	streak := service.DayWarning{Kind: service.WarnStreak, Item: service.Item{Name: "Dark Jeans"}, Days: 3}
	washDue := service.DayWarning{Kind: service.WarnWashDue, Item: service.Item{Name: "Grey Tee"}}

	tests := []struct {
		name    string
		in      pages.DayWarningsInput
		want    []string
		missing []string
	}{
		{
			name: "a blocking problem asks for a look and lists each problem on phones",
			in:   pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{washing, streak}},
			want: []string{
				`id="day-warnings-2026-12-30"`, "data-day-warnings", "border-border bg-highlight text-ink", ">! Needs a look<",
				"2 problems with this plan: White Crew Tee in the wash · Dark Jeans 3 days running", "lg:hidden", "⚠", "💡", "Dark Jeans 3 days running",
			},
			missing: []string{"hx-swap-oob", " tip", "bg-accent", "⚠ 2"},
		},
		{
			name:    "a piece at repair needs a look",
			in:      pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{repair}},
			want:    []string{"bg-highlight text-ink", ">! Needs a look<", "1 problem with this plan: Desert Boots at repair"},
			missing: []string{" tip"},
		},
		{
			name:    "a cold day with no layer needs a look",
			in:      pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{cold}},
			want:    []string{"bg-highlight text-ink", ">! Needs a look<"},
			missing: []string{" tip"},
		},
		{
			name:    "one soft warning is a muted tip",
			in:      pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{streak}, OOB: true},
			want:    []string{"text-muted-foreground inline-flex", ">1 tip<", "1 problem with this plan", `hx-swap-oob="true"`},
			missing: []string{"bg-highlight", "bg-accent", "Needs a look", "⚠"},
		},
		{
			name:    "several soft warnings count as tips",
			in:      pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{streak, washDue}},
			want:    []string{"text-muted-foreground inline-flex", ">2 tips<", "2 problems with this plan"},
			missing: []string{"bg-highlight", "Needs a look", "⚠"},
		},
		{
			name:    "a day with no problems keeps an empty slot to swap into",
			in:      pages.DayWarningsInput{Day: day},
			want:    []string{`id="day-warnings-2026-12-30"`, "empty:hidden"},
			missing: []string{"data-day-warnings", "Needs a look", "tip"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayWarnings(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
