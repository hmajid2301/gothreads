package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

var ErrCareUnavailable = errors.New("care advice unavailable")

type CareHint struct {
	Material string
	Tips     []string
}

var careTips = map[string][]string{
	"cotton":             {"Machine wash at 30–40°C", "Can shrink in a hot dryer"},
	"organic cotton":     {"Machine wash at 30–40°C", "Can shrink in a hot dryer"},
	"linen":              {"Wash cool, line dry", "Iron while slightly damp"},
	"hemp":               {"Wash cool, line dry"},
	"wool":               {"Hand wash cool or wool cycle", "Dry flat, never tumble dry"},
	"merino wool":        {"Wool cycle, cool", "Dry flat; air between wears"},
	"lambswool":          {"Hand wash cool", "Dry flat, never tumble dry"},
	"cashmere":           {"Hand wash cool with wool soap", "Dry flat; fold, don't hang"},
	"alpaca":             {"Hand wash cool", "Dry flat; fold, don't hang"},
	"mohair":             {"Hand wash cool or dry clean", "Dry flat"},
	"angora":             {"Hand wash cool or dry clean", "Dry flat"},
	"camel hair":         {"Dry clean", "Brush and air between wears"},
	"silk":               {"Hand wash cold or dry clean", "Keep out of rain and direct sun"},
	"down":               {"Wash on low with down wash", "Tumble dry low with dryer balls"},
	"feathers":           {"Wash on low with down wash", "Tumble dry low with dryer balls"},
	"leather":            {"Wipe clean; condition a few times a year", "Let it dry naturally if it gets wet"},
	"cowhide leather":    {"Wipe clean; condition a few times a year", "Let it dry naturally if it gets wet"},
	"lambskin leather":   {"Wipe clean; condition gently", "Avoid heavy rain"},
	"goatskin leather":   {"Wipe clean; condition a few times a year"},
	"patent leather":     {"Wipe with a damp cloth", "Store apart to avoid colour transfer"},
	"suede":              {"Avoid rain; use a protector spray", "Brush clean when dry"},
	"nubuck":             {"Avoid rain; use a protector spray", "Brush clean when dry"},
	"shearling":          {"Avoid rain", "Specialist clean only"},
	"fur":                {"Specialist clean only", "Shake out if wet; dry away from heat"},
	"faux leather":       {"Wipe with a damp cloth", "Keep away from heat"},
	"faux fur":           {"Hand wash cool", "Air dry; brush when dry"},
	"viscose":            {"Hand wash cool; may shrink", "Don't wring; dry flat"},
	"rayon":              {"Hand wash cool; may shrink", "Don't wring; dry flat"},
	"modal":              {"Machine wash cool", "Low heat if tumble drying"},
	"lyocell":            {"Wash cool, gentle cycle", "Line dry"},
	"acetate":            {"Hand wash cool or dry clean", "Iron on low"},
	"polyester":          {"Machine wash warm", "Quick to dry; iron on low"},
	"recycled polyester": {"Machine wash warm", "Quick to dry; iron on low"},
	"nylon":              {"Machine wash cool", "Low heat only"},
	"polyamide":          {"Machine wash cool", "Low heat only"},
	"elastane":           {"Avoid hot washes and tumble drying", "Heat ruins the stretch"},
	"acrylic":            {"Machine wash cool", "Dry flat to keep its shape"},
	"denim":              {"Wash inside out, cold, rarely", "Line dry to keep colour"},
	"corduroy":           {"Wash inside out", "Don't press the pile flat"},
	"velvet":             {"Dry clean or hand wash cold", "Steam, don't iron"},
	"fleece":             {"Wash cool, no fabric softener", "Low heat or air dry"},
	"tweed":              {"Dry clean", "Brush and air between wears"},
	"satin":              {"Hand wash cold", "Iron on low, inside out"},
	"chiffon":            {"Hand wash cold", "Don't wring"},
	"lace":               {"Hand wash in a mesh bag", "Dry flat"},
	"gore-tex":           {"Wash with technical wash, no softener", "Tumble dry low to refresh water repellency"},
	"canvas":             {"Spot clean; wash cool", "Air dry"},
}

func CareHints(materials []Material) []CareHint {
	seen := map[string]bool{}
	var hints []CareHint
	for _, m := range materials {
		key := strings.ToLower(strings.TrimSpace(m.Name))
		tips, ok := careTips[key]
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		hints = append(hints, CareHint{Material: m.Name, Tips: tips})
	}
	return hints
}

type SuggestCareInput struct {
	ItemID uuid.UUID
	Photo  string
}

func (s *ItemService) SuggestCare(ctx context.Context, in SuggestCareInput) (Item, error) {
	item, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return Item{}, err
	}
	if s.care == nil {
		return Item{}, ErrCareUnavailable
	}

	materials := make([]string, len(item.Materials))
	for i, m := range item.Materials {
		materials[i] = m.String()
	}
	facts := ai.CareItem{Name: item.Name, Category: item.Category, Materials: materials}
	var tips []string
	var notice string
	if in.Photo != "" {
		owner := identity.GetFromContext(ctx).UserID
		key, err := carePhotoKey(item, carePhotoChoice{Owner: owner, Photo: in.Photo})
		if err != nil {
			return Item{}, err
		}
		visionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var batch aiPhotoBatch
		notice = "Couldn’t check the selected photo."
		if batch.appendImage(visionCtx, storedAIPhoto{Reader: s.photos, Key: key, Label: "Selected care label photo"}) {
			label, err := s.care.ReadCareLabel(visionCtx, ai.CareLabelInput{Item: facts, Photo: batch.photos[0]})
			if err == nil {
				if label.Readable && len(label.Tips) > 0 {
					tips, notice = label.Tips, ""
				} else {
					notice = "Couldn’t read the care label."
				}
			}
		}
		cancel()
	}
	if len(tips) == 0 {
		if ctx.Err() != nil {
			return Item{}, fmt.Errorf("failed to suggest care: %w", ctx.Err())
		}
		tips, err = s.care.SuggestCare(ctx, facts)
		if err != nil || len(tips) == 0 {
			return Item{}, ErrCareUnavailable
		}
	}
	if notice != "" {
		tips = append([]string{notice}, tips...)
	}

	item.CareAI = strings.Join(tips, "\n")
	n, err := s.queries.SetItemCareAI(ctx, db.SetItemCareAIParams{ID: in.ItemID, CareAi: optionalStringParam(item.CareAI)})
	if err != nil {
		return Item{}, fmt.Errorf("failed to save care advice: %w", err)
	}
	if n == 0 {
		return Item{}, ErrItemNotFound
	}
	return item, nil
}

type carePhotoChoice struct {
	Owner uuid.UUID
	Photo string
}

func carePhotoKey(item Item, choice carePhotoChoice) (string, error) {
	if choice.Owner == uuid.Nil || item.UserID != choice.Owner {
		return "", ErrItemNotFound
	}
	if choice.Photo == "cover" && item.ImageURL != "" {
		return itemCoverKey(item, choice.Owner), nil
	}
	id, err := uuid.FromString(choice.Photo)
	if err != nil {
		return "", ErrItemNotFound
	}
	for _, photo := range item.Photos {
		if photo.ID == id {
			return aiPhotoKey(photo.ImageURL, fmt.Sprintf("items/%s/photos/%s/", choice.Owner, item.ID)), nil
		}
	}
	return "", ErrItemNotFound
}
