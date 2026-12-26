package components

import (
	"fmt"
	"image/color"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
)

type OutfitOGCardInput struct {
	Outfit service.Outfit
	Owner  string
}

func OutfitOGCard(in OutfitOGCardInput) ogcard.Card {
	public := OutfitCardInput{Outfit: in.Outfit, Public: true}
	moves, more := outfitCardMoves(in.Outfit.Items)
	card := ogcard.Card{
		Name:    in.Outfit.Name,
		Type:    outfitCardType(public),
		Frame:   OutfitCardKindFor(in.Outfit.ID).FrameColour(),
		HeroKey: storedImageKey(OutfitCardHero(in.Outfit)),
		More:    more,
	}
	if !in.Outfit.ID.IsNil() {
		card.Code = OutfitCode(in.Outfit.ID)
	}
	if owner := strings.TrimSpace(in.Owner); owner != "" {
		card.Owner = fmt.Sprintf("by %s", owner)
	}
	for _, item := range moves {
		card.Pieces = append(card.Pieces, ogcard.Piece{
			Name: item.Name, Brand: item.Brand, ImageKey: storedImageKey(item.ImageURL), Fill: categoryFill(item.Category),
		})
	}
	for _, stat := range outfitCardPublicStats(in.Outfit) {
		card.Stats = append(card.Stats, ogcard.Stat{Label: stat.Label, Value: stat.Value})
	}
	return card
}

func (k OutfitCardKind) FrameColour() color.RGBA {
	switch k {
	case OutfitCardEffect:
		return ogcard.Primary
	case OutfitCardSpell:
		return ogcard.Secondary
	case OutfitCardTrap:
		return ogcard.Accent
	case OutfitCardRitual:
		return ogcard.Info
	default:
		return ogcard.Highlight
	}
}

func categoryFill(category string) color.RGBA {
	switch category {
	case "Tops":
		return ogcard.Accent
	case "Bottoms":
		return ogcard.Info
	case "Shoes":
		return ogcard.Primary
	case "Outerwear":
		return ogcard.Secondary
	case "Accessories":
		return ogcard.Highlight
	case "Dresses":
		return ogcard.Lilac
	default:
		return ogcard.Surface
	}
}

func storedImageKey(url string) string {
	key, ok := strings.CutPrefix(url, "/images/")
	if !ok {
		return ""
	}
	return key
}
