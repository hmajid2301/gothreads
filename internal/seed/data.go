package seed

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	defaultThreshold  = 5
	wearSpacingInDays = 7
)

type ItemSeed struct {
	Key            string
	Name           string
	Category       string
	Brand          string
	Price          string
	Image          string
	WearsSinceWash int
	Threshold      int
	Seasons        []string
	Favourite      bool
	WearCount      int
	LastDaysAgo    int
}

type OutfitSeed struct {
	Key         string
	Name        string
	ItemKeys    []string
	Tags        []string
	Seasons     []string
	Favourite   bool
	WearCount   int
	LastDaysAgo int
}

type WearSeed struct {
	ItemKey string
	DaysAgo int
}

type CalendarDaySeed struct {
	OutfitKey string
	DaysAgo   int
	Worn      bool
}

var Items = []ItemSeed{
	{Key: "bomber", Name: "Rust Bomber Jacket", Category: "Outerwear", Brand: "Arket", Price: "£120", Image: "images/bomber.jpg", WearsSinceWash: 4, Threshold: defaultThreshold, Seasons: []string{"spring", "autumn"}, Favourite: true, WearCount: 4, LastDaysAgo: 0},
	{Key: "leather", Name: "Black Leather Jacket", Category: "Outerwear", Brand: "AllSaints", Price: "£349", Image: "images/leather.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, WearCount: 2, LastDaysAgo: 3},
	{Key: "suit", Name: "Navy Check Suit", Category: "Outerwear", Brand: "Suitsupply", Price: "£499", Image: "images/suit.jpg", WearsSinceWash: 5, Threshold: defaultThreshold, WearCount: 5, LastDaysAgo: 1},
	{Key: "poncho", Name: "Cream Knit Poncho", Category: "Outerwear", Brand: "& Other Stories", Price: "£89", Image: "images/poncho.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, WearCount: 2, LastDaysAgo: 5},
	{Key: "white-tee", Name: "White Crew Tee", Category: "Tops", Brand: "Uniqlo", Price: "£14.90", Image: "images/white-tee.jpg", WearsSinceWash: 4, Threshold: defaultThreshold, WearCount: 4, LastDaysAgo: 0},
	{Key: "grey-tee", Name: "Grey Everyday Tee", Category: "Tops", Brand: "COS", Price: "£25", Image: "images/grey-tee.jpg", WearsSinceWash: 4, Threshold: defaultThreshold, WearCount: 4, LastDaysAgo: 3},
	{Key: "cat-tee", Name: "Graphic Cat Tee", Category: "Tops", Brand: "Kapital", Price: "£65", Image: "images/cat-tee.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, Seasons: []string{"summer"}, WearCount: 2, LastDaysAgo: 40},
	{Key: "chambray", Name: "Chambray Shirt", Category: "Tops", Brand: "J.Crew", Price: "£59", Image: "images/chambray.jpg", WearsSinceWash: 7, Threshold: defaultThreshold, WearCount: 7, LastDaysAgo: 1},
	{Key: "dark-jeans", Name: "Dark Straight Jeans", Category: "Bottoms", Brand: "Levi's", Price: "£90", Image: "images/dark-jeans.jpg", WearsSinceWash: 8, Threshold: defaultThreshold, WearCount: 8, LastDaysAgo: 0},
	{Key: "levis", Name: "Levi's 501 Stack", Category: "Bottoms", Brand: "Levi's", Price: "£100", Image: "images/levis.jpg", WearsSinceWash: 4, Threshold: defaultThreshold, WearCount: 4, LastDaysAgo: 3},
	{Key: "tan-sneakers", Name: "Tan Leather Sneakers", Category: "Shoes", Brand: "Nike", Price: "£110", Image: "images/tan-sneakers.jpg", WearsSinceWash: 6, Threshold: defaultThreshold, WearCount: 6, LastDaysAgo: 0},
	{Key: "court", Name: "White Court Sneakers", Category: "Shoes", Brand: "Puma", Price: "£75", Image: "images/court.jpg", WearsSinceWash: 4, Threshold: defaultThreshold, WearCount: 4, LastDaysAgo: 3},
	{Key: "runners", Name: "Grey Runners", Category: "Shoes", Brand: "Nike", Price: "£95", Image: "images/runners.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, WearCount: 2, LastDaysAgo: 5},
	{Key: "boots", Name: "Brown Work Boots", Category: "Shoes", Brand: "Red Wing", Price: "£320", Image: "images/boots.jpg", WearsSinceWash: 5, Threshold: defaultThreshold, WearCount: 5, LastDaysAgo: 1},
	{Key: "red-bag", Name: "Red Top-Handle Bag", Category: "Accessories", Brand: "Strathberry", Price: "£450", Image: "images/red-bag.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, WearCount: 2, LastDaysAgo: 8},
	{Key: "cap", Name: "White Trucker Cap", Category: "Accessories", Brand: "Carhartt", Price: "£25", Image: "images/cap.jpg", WearsSinceWash: 2, Threshold: defaultThreshold, Seasons: []string{"summer"}, WearCount: 2, LastDaysAgo: 40},
}

var Outfits = []OutfitSeed{
	{Key: "market", Name: "Saturday Market Run", ItemKeys: []string{"bomber", "white-tee", "dark-jeans", "tan-sneakers"}, Tags: []string{"casual", "weekend"}, Seasons: []string{"autumn"}, WearCount: 4, LastDaysAgo: 0},
	{Key: "office", Name: "Office Tuesday", ItemKeys: []string{"suit", "chambray", "boots"}, Tags: []string{"business casual"}, Seasons: []string{"autumn", "winter"}, WearCount: 4, LastDaysAgo: 1},
	{Key: "gig", Name: "Gig Night", ItemKeys: []string{"leather", "grey-tee", "levis", "court"}, Tags: []string{"date night"}, Seasons: []string{"autumn", "winter"}, Favourite: true, WearCount: 2, LastDaysAgo: 3},
	{Key: "cosy", Name: "Cosy Sunday", ItemKeys: []string{"poncho", "grey-tee", "dark-jeans", "runners"}, Tags: []string{"weekend"}, Seasons: []string{"winter"}, WearCount: 2, LastDaysAgo: 5},
	{Key: "brunch", Name: "Brunch with Sam", ItemKeys: []string{"chambray", "dark-jeans", "tan-sneakers", "red-bag"}, Tags: []string{"weekend"}, WearCount: 2, LastDaysAgo: 8},
	{Key: "park", Name: "Summer Park Day", ItemKeys: []string{"cat-tee", "levis", "court", "cap"}, Tags: []string{"casual"}, Seasons: []string{"summer"}, WearCount: 2, LastDaysAgo: 40},
	{Key: "roast", Name: "Sunday Roast", ItemKeys: []string{"leather", "chambray", "levis", "boots"}, Tags: []string{"weekend"}, Seasons: []string{"autumn", "winter"}, WearCount: 3, LastDaysAgo: 44},
	{Key: "commute", Name: "Rainy Commute", ItemKeys: []string{"leather", "chambray", "dark-jeans", "boots"}, Tags: []string{"business casual"}, Seasons: []string{"autumn", "winter"}, WearCount: 5, LastDaysAgo: 52},
	{Key: "airport", Name: "Airport Comfy", ItemKeys: []string{"poncho", "white-tee", "levis", "runners"}, Tags: []string{"travel"}, WearCount: 1, LastDaysAgo: 63},
}

var Wears = buildWears(Items)

var Calendar = buildCalendar(Outfits)

func buildWears(items []ItemSeed) []WearSeed {
	wears := make([]WearSeed, 0, 63)
	for _, item := range items {
		for i := range item.WearCount {
			wears = append(wears, WearSeed{ItemKey: item.Key, DaysAgo: item.LastDaysAgo + i*wearSpacingInDays})
		}
	}
	return wears
}

func buildCalendar(outfits []OutfitSeed) []CalendarDaySeed {
	used := make(map[int]bool, len(outfits))
	for _, outfit := range outfits {
		used[outfit.LastDaysAgo] = true
	}
	days := make([]CalendarDaySeed, 0, 25)
	for _, outfit := range outfits {
		day := outfit.LastDaysAgo
		days = append(days, CalendarDaySeed{OutfitKey: outfit.Key, DaysAgo: day, Worn: true})
		for range outfit.WearCount - 1 {
			day += wearSpacingInDays
			for used[day] {
				day++
			}
			used[day] = true
			days = append(days, CalendarDaySeed{OutfitKey: outfit.Key, DaysAgo: day, Worn: true})
		}
	}
	return days
}

func Validate() error {
	itemKeys := make(map[string]bool, len(Items))
	for _, item := range Items {
		if item.Key == "" {
			return errors.New("item with empty key")
		}
		if itemKeys[item.Key] {
			return fmt.Errorf("duplicate item key %q", item.Key)
		}
		itemKeys[item.Key] = true
		for _, season := range item.Seasons {
			if season == "" {
				return fmt.Errorf("item %q has an empty season", item.Key)
			}
		}
		info, err := os.Stat(resolveImage(item.Image))
		if err != nil {
			return fmt.Errorf("failed to find image for item %q: %w", item.Key, err)
		}
		if info.IsDir() {
			return fmt.Errorf("image path for item %q is a directory: %s", item.Key, item.Image)
		}
	}

	outfitKeys := make(map[string]bool, len(Outfits))
	for _, outfit := range Outfits {
		if outfit.Key == "" {
			return errors.New("outfit with empty key")
		}
		if outfitKeys[outfit.Key] {
			return fmt.Errorf("duplicate outfit key %q", outfit.Key)
		}
		outfitKeys[outfit.Key] = true
		for _, key := range outfit.ItemKeys {
			if !itemKeys[key] {
				return fmt.Errorf("outfit %q references unknown item %q", outfit.Key, key)
			}
		}
		for _, tag := range outfit.Tags {
			if tag == "" {
				return fmt.Errorf("outfit %q has an empty tag", outfit.Key)
			}
		}
		for _, season := range outfit.Seasons {
			if season == "" {
				return fmt.Errorf("outfit %q has an empty season", outfit.Key)
			}
		}
	}

	for _, wear := range Wears {
		if !itemKeys[wear.ItemKey] {
			return fmt.Errorf("wear references unknown item %q", wear.ItemKey)
		}
		if wear.DaysAgo < 0 {
			return fmt.Errorf("wear for item %q has negative days ago %d", wear.ItemKey, wear.DaysAgo)
		}
	}

	calendarDays := make(map[int]bool, len(Calendar))
	for _, day := range Calendar {
		if !outfitKeys[day.OutfitKey] {
			return fmt.Errorf("calendar day references unknown outfit %q", day.OutfitKey)
		}
		if day.DaysAgo < 0 {
			return fmt.Errorf("calendar day for outfit %q has negative days ago %d", day.OutfitKey, day.DaysAgo)
		}
		if calendarDays[day.DaysAgo] {
			return fmt.Errorf("duplicate calendar day %d days ago", day.DaysAgo)
		}
		calendarDays[day.DaysAgo] = true
	}
	return nil
}

func resolveImage(image string) string {
	if filepath.IsAbs(image) {
		return image
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return image
	}
	return filepath.Join(filepath.Dir(file), image)
}
