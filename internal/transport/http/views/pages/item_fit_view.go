package pages

import (
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
)

func fitSourceLine(f service.ItemFit) string {
	switch {
	case !f.Level.Valid():
		return "Tap a level, or run a fit check from your photos"
	case f.SetBy == service.FitSetByAI:
		return fmt.Sprintf("AI check · %s · tap a level to change", f.SetAt.Format("2 Jan"))
	default:
		return fmt.Sprintf("Set by you · %s", f.SetAt.Format("2 Jan"))
	}
}

func fitEventLine(e service.FitEvent) string {
	if e.SetBy == service.FitSetByAI {
		return fmt.Sprintf("AI check · %s", e.CreatedAt.Format("2 Jan"))
	}
	return fmt.Sprintf("set by you · %s", e.CreatedAt.Format("2 Jan"))
}

func setByWord(by service.FitSetBy) string {
	if by == service.FitSetByAI {
		return "AI check"
	}
	return "you"
}

func firstPose(photos []service.FitPhoto) string {
	if len(photos) == 0 {
		return ""
	}
	return string(photos[0].Pose)
}

func pinFill(status string) string {
	switch status {
	case "ok":
		return "bg-secondary"
	case "watch":
		return "bg-highlight"
	}
	return "bg-accent"
}

func pinStyle(f service.FitFinding) string {
	return fmt.Sprintf("left:%d%%;top:%d%%", int(*f.X*100), int(*f.Y*100))
}

func photoFor(photos []service.FitPhoto, pose service.FitPose) *service.FitPhoto {
	for i := range photos {
		if photos[i].Pose == pose {
			return &photos[i]
		}
	}
	return nil
}

func poseProgressWidth(n int) string {
	return [...]string{"w-0", "w-1/5", "w-2/5", "w-3/5", "w-4/5", "w-full"}[min(max(n, 0), 5)]
}

func guideTitle(guides []service.FitGuide, id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	for _, g := range guides {
		if g.ID == id {
			return g.Title
		}
	}
	return ""
}

func itemIDParam(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func itemVals(item *service.Item) string {
	if item == nil {
		return "{}"
	}
	return fmt.Sprintf(`{"item_id":%q}`, item.ID)
}

func moveVals(item *service.Item, delta int) string {
	if item == nil {
		return fmt.Sprintf(`{"delta":%d}`, delta)
	}
	return fmt.Sprintf(`{"delta":%d,"item_id":%q}`, delta, item.ID)
}

func categoryVals(in FitRulesPageInput) string {
	if in.Item == nil {
		return fmt.Sprintf(`{"category":%q}`, in.Category)
	}
	return fmt.Sprintf(`{"category":%q,"item_id":%q}`, in.Category, in.Item.ID)
}

func acceptVals(in FitRuleSuggestionsInput, s ai.FitRuleSuggestion) string {
	b, _ := json.Marshal(map[string]string{"name": s.Name, "rule": s.Rule, "guide_id": in.GuideID.String(), "item_id": itemIDParam(in.ItemID)})
	return string(b)
}
