package pages

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"gothreads/internal/service"
)

type OutfitsView struct {
	Outfits            []service.Outfit
	Tags               []service.TagCount
	Tab                string
	Tag                string
	Season             string
	Sort               service.OutfitSort
	Today              time.Time
	NeedsWardrobeItems bool
	Collection         *service.Collection
}

func (v OutfitsView) subtitle() string {
	switch {
	case v.Tab == "fav":
		return fmt.Sprintf("%d favourite outfits", len(v.Outfits))
	case v.Tab == "archived":
		return fmt.Sprintf("%d archived outfits", len(v.Outfits))
	case v.Tab == "season" && v.Season != "":
		return fmt.Sprintf("%d %s outfits", len(v.Outfits), service.SeasonLabel(v.Season))
	case v.Tag != "":
		return fmt.Sprintf("%d #%s outfits", len(v.Outfits), v.Tag)
	default:
		return fmt.Sprintf("%d outfits saved", len(v.Outfits))
	}
}

func (v OutfitsView) seasonSegmentLabel() string {
	if v.Season != "" {
		return service.SeasonLabel(v.Season)
	}
	return "In season"
}

func outfitsURL(tab, tag string, sort service.OutfitSort) string {
	vals := url.Values{}
	switch tab {
	case "fav":
		vals.Set("fav", "1")
	case "all":
		vals.Set("tab", "all")
	case "archived":
		vals.Set("archived", "1")
	}
	if tag != "" {
		vals.Set("tag", tag)
	}
	if sort != "" && sort != service.SortLongestWorn {
		vals.Set("sort", string(sort))
	}
	if len(vals) == 0 {
		return "/outfits"
	}
	return "/outfits?" + vals.Encode()
}

func outfitLastWornLine(outfit service.Outfit, today time.Time) string {
	if outfit.WornCount == 0 {
		return "Never worn"
	}
	days := int(today.Truncate(24*time.Hour).Sub(outfit.LastWorn.Truncate(24*time.Hour)).Hours() / 24)
	if days <= 0 {
		return "Worn today"
	}
	return fmt.Sprintf("Last worn %dd ago", days)
}

func outfitCardLine(outfit service.Outfit, today time.Time) string {
	if outfit.WornCount == 0 {
		return "Never worn"
	}
	return fmt.Sprintf("%s · %d×", outfitLastWornLine(outfit, today), outfit.WornCount)
}

func outfitCardStale(outfit service.Outfit, today time.Time) bool {
	if outfit.WornCount == 0 {
		return true
	}
	days := int(today.Truncate(24*time.Hour).Sub(outfit.LastWorn.Truncate(24*time.Hour)).Hours() / 24)
	return days >= service.NotWornDays
}

func outfitTagLine(tags []string) string {
	hashed := make([]string, len(tags))
	for i, tag := range tags {
		hashed[i] = "#" + tag
	}
	return strings.Join(hashed, " ")
}

func outfitWearHeadline(outfit service.Outfit, today time.Time) string {
	switch {
	case outfit.WornCount == 0:
		return "Never worn"
	case outfit.LastWorn.Format("2006-01-02") == today.Format("2006-01-02"):
		return "Worn today"
	default:
		return fmt.Sprintf("Last worn %s", outfit.LastWorn.Format("2 Jan"))
	}
}

func itemDueForWash(item service.Item) bool {
	return item.InWash || item.Laundry.Threshold > 0 && item.Laundry.WearsSinceWash >= item.Laundry.Threshold
}

func outfitScoreSticker(outfit service.Outfit) string {
	switch {
	case outfit.ManualRating != nil:
		return fmt.Sprintf("%d/10", *outfit.ManualRating)
	case outfit.AIRatingScore != nil:
		return fmt.Sprintf("AI · %d/10", *outfit.AIRatingScore)
	default:
		return ""
	}
}

func outfitScoreLabel(outfit service.Outfit) string {
	switch {
	case outfit.ManualRating != nil:
		return fmt.Sprintf("Your rating: %d out of 10", *outfit.ManualRating)
	case outfit.AIRatingScore != nil:
		return fmt.Sprintf("AI rating: %d out of 10", *outfit.AIRatingScore)
	default:
		return ""
	}
}
