package pages_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemFitViews(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	checkID := uuid.Must(uuid.NewV7())
	setAt := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	x, y := 0.2, 0.3
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear"}
	rated := item
	rated.Fit = service.ItemFit{Level: service.FitBadly, SetAt: setAt, SetBy: service.FitSetByAI, CheckID: checkID}
	photos := []service.FitPhoto{{Pose: service.FitPoseFront, ImageURL: "/images/f.png"}, {Pose: service.FitPoseArmsUp, ImageURL: "/images/a.png"}}
	findings := []service.FitFinding{
		{Rule: "Shoulders", Status: "ok", Note: "On the edge", Pose: service.FitPoseFront, X: &x, Y: &y},
		{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: service.FitPoseArmsUp},
	}
	done := service.FitCheck{ID: checkID, ItemID: itemID, Status: "done", Level: service.FitBadly, Verdict: "Too tight to layer", Tip: "Size up to an L", Findings: findings}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		missing []string
	}{
		{
			name:    "fit tab unchecked without photos",
			page:    pages.ItemFitTab(service.ItemFitView{Item: item, RuleCount: 5}),
			want:    []string{"Fit on you", "Not checked yet", "Add a fit photo first", fmt.Sprintf(`href="/items/%s/fit/photos"`, itemID), "5 Outerwear fit rules", `href="/fit/rules/Outerwear?item=` + itemID.String()},
			missing: []string{fmt.Sprintf(`hx-post="/items/%s/fit/checks"`, itemID), "History"},
		},
		{
			name: "fit tab with saved check",
			page: pages.ItemFitTab(service.ItemFitView{
				Item: rated, Photos: photos, LastCheck: &done, RuleCount: 5,
				Events: []service.FitEvent{{Level: service.FitBadly, SetBy: service.FitSetByAI, CreatedAt: setAt}, {Level: service.FitWell, SetBy: service.FitSetByYou, CreatedAt: setAt.AddDate(0, -2, 0)}},
			}),
			want: []string{"Fits badly", "Too tight to layer", "AI check · 17 Dec", "Room to layer", "too tight", fmt.Sprintf(`hx-post="/items/%s/fit/checks"`, itemID), "Check fit again", "Fit photos (2 of 5)", "History", "set by you · 17 Oct", `src="/images/f.png?w=480"`},
		},
		{
			name: "fit tab set by you",
			page: pages.ItemFitTab(service.ItemFitView{Item: func() service.Item { i := rated; i.Fit.SetBy = service.FitSetByYou; return i }(), RuleCount: 3}),
			want: []string{"Set by you · 17 Dec"},
		},
		{
			name:    "pending check polls",
			page:    pages.FitCheckPage(pages.FitCheckPageInput{Item: item, Check: service.FitCheck{ID: checkID, Status: "pending"}, Photos: photos}),
			want:    []string{"Checking fit…", `hx-trigger="every 2s"`, fmt.Sprintf(`hx-get="/items/%s/fit/checks/%s?poll=1"`, itemID, checkID), "You can leave this page", "Cancel"},
			missing: []string{"Save"},
		},
		{
			name: "one fit photo in pending copy",
			page: pages.FitCheckPage(pages.FitCheckPageInput{Item: item, Check: service.FitCheck{ID: checkID, Status: "pending"}, Photos: photos[:1]}),
			want: []string{"Comparing 1 photo against"},
		},
		{
			name: "done check offers save with the proposed level",
			page: pages.FitCheckPage(pages.FitCheckPageInput{Item: item, Check: done, Photos: photos, Previous: service.ItemFit{Level: service.FitWell, SetBy: service.FitSetByYou, SetAt: setAt}}),
			want: []string{
				"Too tight to layer", "Size up to an L", `x-data="{ level: 2 }"`, "Was: Fits well (you, 17 Dec)",
				fmt.Sprintf(`hx-post="/items/%s/fit/checks/%s/save"`, itemID, checkID),
				fmt.Sprintf(`hx-post="/items/%s/fit/checks/%s/discard"`, itemID, checkID),
				"left:20%;top:30%", "Room to layer",
			},
			missing: []string{"every 2s"},
		},
		{
			name:    "failed check offers retry",
			page:    pages.FitCheckPage(pages.FitCheckPageInput{Item: item, Check: service.FitCheck{ID: checkID, Status: "failed"}, Photos: photos}),
			want:    []string{"Couldn't check the fit", "Try again", fmt.Sprintf(`hx-post="/items/%s/fit/checks"`, itemID)},
			missing: []string{"/save"},
		},
		{
			name:    "item page shows two tabs and the fit section",
			page:    pages.ItemDetailPage(pages.ItemDetailInput{Item: rated, Today: "2026-12-20"}),
			want:    []string{`aria-label="Item sections"`, fmt.Sprintf(`href="/items/%s"`, itemID), fmt.Sprintf(`href="/items/%s?tab=history"`, itemID), `id="fit"`, `id="item-fit-row"`, "Fits badly", "Fit details", `id="item-tab"`, "Details"},
			missing: []string{"Wear history", "?tab=fit", "?tab=wear", "?tab=overview"},
		},
		{
			name:    "item page history tab loads wears",
			page:    pages.ItemDetailPage(pages.ItemDetailInput{Item: item, Tab: "history"}),
			want:    []string{fmt.Sprintf(`hx-get="/items/%s/wears"`, itemID)},
			missing: []string{`id="fit"`, `id="care-repairs"`},
		},
		{
			name:    "fit row with a check uses its date and tip",
			page:    pages.ItemFitRow(pages.ItemFitRowInput{Item: rated, LastCheck: &service.FitCheck{Tip: "Size up to an L", CreatedAt: setAt}, Today: setAt}, false),
			want:    []string{"Fits badly</span>", ">checked 17 Dec · Size up to an L</p>", fmt.Sprintf(`hx-post="/items/%s/fit/checks"`, itemID), "Re-check"},
			missing: []string{"hx-swap-oob", "Add fit photos"},
		},
		{
			name: "fit row from another year shows the year",
			page: pages.ItemFitRow(pages.ItemFitRowInput{Item: rated, LastCheck: &service.FitCheck{CreatedAt: setAt}, Today: setAt.AddDate(1, 0, 0)}, true),
			want: []string{">checked 17 Dec 2026</p>", `hx-swap-oob="true"`},
		},
		{
			name:    "fit row without a check falls back to the size note",
			page:    pages.ItemFitRow(pages.ItemFitRowInput{Item: service.Item{ID: itemID, Fit: service.ItemFit{Level: service.FitWell}, Size: service.ItemSize{FitNote: "Runs small"}}, Today: setAt}, false),
			want:    []string{"Fits well</span>", ">Runs small</p>", fmt.Sprintf(`href="/items/%s/fit/photos"`, itemID), ">Add fit photos<"},
			missing: []string{"checked", "Re-check"},
		},
		{
			name: "fit row with nothing set",
			page: pages.ItemFitRow(pages.ItemFitRowInput{Item: item, Today: setAt}, false),
			want: []string{"Not checked yet</span>", "></p>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.NotContains(t, html, "★")
		})
	}
}
