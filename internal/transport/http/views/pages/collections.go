package pages

import (
	"encoding/json"
	"fmt"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/transport/http/views/components"
)

const (
	CollectionCreateErrorsID = "collection-create-errors"
	CollectionEditErrorsID   = "collection-edit-errors"
)

type CollectionsView struct {
	Collections []service.Collection
	Season      string
}

func collectionsURL(season string) string {
	if season == "" {
		return "/collections"
	}
	return fmt.Sprintf("/collections?season=%s", season)
}

func collectionURL(c service.Collection) string {
	return fmt.Sprintf("/collections/%s", c.ID)
}

func collectionItemCount(c service.Collection) string {
	return plural(c.Active, "item")
}

func collectionProgressText(c service.Collection) string {
	if c.Target == nil {
		return ""
	}
	return fmt.Sprintf("%d/%d", c.Active, *c.Target)
}

func collectionProgressPercent(c service.Collection) int {
	if c.Target == nil || *c.Target == 0 {
		return 0
	}
	return min(100, c.Active*100 / *c.Target)
}

func collectionValid(res outfitformula.Result) string {
	if res.Capped {
		return fmt.Sprintf("%s+ outfits", formatThousands(res.Valid))
	}
	if res.Valid == 1 {
		return "1 outfit"
	}
	return fmt.Sprintf("%s outfits", formatThousands(res.Valid))
}

func formatThousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

type collectionRejection struct {
	Label string
	N     int
}

func collectionRejections(res outfitformula.Result) []collectionRejection {
	all := []collectionRejection{
		{Label: "Season", N: res.Rejected.Season},
		{Label: "Formality", N: res.Rejected.Formality},
		{Label: "Pattern", N: res.Rejected.Pattern},
		{Label: "Colour", N: res.Rejected.Colour},
	}
	out := make([]collectionRejection, 0, len(all))
	for _, r := range all {
		if r.N > 0 {
			out = append(out, r)
		}
	}
	return out
}

func collectionHint(d service.CollectionDetail) string {
	has := map[string]bool{}
	for _, g := range d.Groups {
		for _, item := range g.Items {
			if !item.IsDraft {
				has[g.Label] = true
			}
		}
	}
	core := (has["Tops"] && has["Bottoms"]) || has["Dresses"]
	switch {
	case !core && !has["Shoes"]:
		return "Add a top and a bottom (or a dress), and a pair of shoes, to make an outfit."
	case !core:
		return "Add a top and a bottom, or a dress, to make an outfit."
	case !has["Shoes"]:
		return "Add a pair of shoes to make an outfit."
	default:
		return "Every combination breaks a rule. See why below."
	}
}

func seasonChoices() []string {
	return service.CollectionSeasons
}

func collectionSeason(c *service.Collection) string {
	if c == nil {
		return ""
	}
	return c.Season
}

func collectionTarget(c *service.Collection) string {
	if c == nil || c.Target == nil {
		return ""
	}
	return fmt.Sprint(*c.Target)
}

func collectionName(c *service.Collection) string {
	if c == nil {
		return ""
	}
	return c.Name
}

func collectionDescription(c *service.Collection) string {
	if c == nil {
		return ""
	}
	return c.Description
}

func collectionCreateDetail(name string, itemIDs []string, field, id string) string {
	detail := map[string]any{"name": name, "item_ids": itemIDs}
	if field != "" {
		detail[field] = id
	}
	raw, _ := json.Marshal(detail)
	return fmt.Sprintf("$dispatch('open-collection-create', %s)", raw)
}

func collectionToday() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func collectionThumb(item service.Item) components.ItemThumbData {
	thumb := components.ThumbFromItem(item)
	thumb.Backdrop = components.ItemBackdrop(item)
	return thumb
}
