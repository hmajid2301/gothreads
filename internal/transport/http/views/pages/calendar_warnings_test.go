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
	streak := service.DayWarning{Kind: service.WarnStreak, Item: service.Item{Name: "Dark Jeans"}, Days: 3}

	tests := []struct {
		name    string
		in      pages.DayWarningsInput
		want    []string
		missing []string
	}{
		{
			name: "week chip is pink when something blocks the plan and lists each problem on phones",
			in:   pages.DayWarningsInput{Day: day, Week: true, Warnings: []service.DayWarning{washing, streak}},
			want: []string{
				`id="day-warnings-2026-12-30"`, "data-day-warnings", "border-border bg-accent text-ink", "⚠ 2",
				"2 problems with this plan: White Crew Tee in the wash · Dark Jeans 3 days running", "lg:hidden", "💡", "Dark Jeans 3 days running",
			},
			missing: []string{"hx-swap-oob", "bg-highlight text-ink"},
		},
		{
			name:    "advice alone is yellow",
			in:      pages.DayWarningsInput{Day: day, Week: true, Warnings: []service.DayWarning{streak}, OOB: true},
			want:    []string{"border-border bg-highlight text-ink", "⚠ 1", "1 problem with this plan", `hx-swap-oob="true"`},
			missing: []string{"bg-accent"},
		},
		{
			name:    "a day with no problems keeps an empty slot to swap into",
			in:      pages.DayWarningsInput{Day: day, Week: true},
			want:    []string{`id="day-warnings-2026-12-30"`, "empty:hidden"},
			missing: []string{"data-day-warnings", "⚠"},
		},
		{
			name:    "month chip is compact with a dot on phones",
			in:      pages.DayWarningsInput{Day: day, Warnings: []service.DayWarning{streak}},
			want:    []string{`class="contents"`, "md:inline-flex", "bg-highlight border-border absolute", "⚠ 1"},
			missing: []string{"lg:hidden"},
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
