package seed

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
)

const (
	wearSpacingInDays = 7
)

//go:embed images/*.jpg images/cutouts/*.webp
var imagesFS embed.FS

var validSeasons = map[string]bool{
	"spring": true,
	"summer": true,
	"autumn": true,
	"winter": true,
}

type ItemSeed struct {
	Key       string
	Name      string
	Category  string
	Brand     string
	Price     string
	Image     string
	Threshold int
	Materials []service.Material
	Seasons   []string
	Favourite bool
	Outerwear string
	Accessory string
	Formality string
	Swatch    string
	Pattern   string
	Retailer  string
	Size      *service.Size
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
	Occasions   []string
}

type CalendarDaySeed struct {
	OutfitKey string
	DaysAgo   int
	Worn      bool
}

type PlannedDaySeed struct {
	OutfitKey string
	DaysAhead int
}

var Items = []ItemSeed{
	{Key: "bomber", Name: "Rust Bomber Jacket", Category: "Outerwear", Brand: "Arket", Price: "£120", Image: "images/bomber.jpg", Materials: []service.Material{{Name: "Nylon"}}, Seasons: []string{"spring", "autumn"}, Favourite: true, Formality: "casual", Swatch: "Orange", Retailer: "Selfridges", Size: letter("M")},
	{Key: "leather", Name: "Black Leather Jacket", Category: "Outerwear", Brand: "AllSaints", Price: "£349", Image: "images/leather.jpg", Materials: []service.Material{{Name: "Lambskin leather"}}, Formality: "smart_casual", Swatch: "Black", Retailer: "Selfridges", Size: letter("M")},
	{Key: "suit", Name: "Navy Check Suit", Category: "Outerwear", Brand: "Suitsupply", Price: "£499", Image: "images/suit.jpg", Materials: []service.Material{{Name: "Wool"}}, Threshold: 4, Outerwear: "Suit", Formality: "smart", Swatch: "Navy", Pattern: "check", Retailer: "Suitsupply", Size: &service.Size{System: service.SizeUKTailored, Value: "40R"}},
	{Key: "cardigan", Name: "White Shawl-Collar Cardigan", Category: "Outerwear", Brand: "Drake's", Price: "£195", Image: "images/cardigan.jpg", Materials: []service.Material{{Name: "Lambswool"}}, Formality: "casual", Swatch: "White", Pattern: "knit", Size: letter("L")},
	{Key: "white-tee", Name: "White Crew Tee", Category: "Tops", Brand: "Uniqlo", Price: "£14.90", Image: "images/white-tee.jpg", Materials: []service.Material{{Name: "Cotton"}}, Threshold: 6, Formality: "casual", Swatch: "White", Size: letter("M")},
	{Key: "grey-tee", Name: "Grey Everyday Tee", Category: "Tops", Brand: "COS", Price: "£25", Image: "images/grey-tee.jpg", Materials: []service.Material{{Name: "Cotton", Percent: pct(95)}, {Name: "Elastane", Percent: pct(5)}}, Formality: "casual", Swatch: "Grey", Size: letter("M")},
	{Key: "cat-tee", Name: "Graphic Cat Tee", Category: "Tops", Brand: "Kapital", Price: "£65", Image: "images/cat-tee.jpg", Materials: []service.Material{{Name: "Cotton"}}, Seasons: []string{"summer"}, Formality: "casual", Swatch: "White", Size: letter("L")},
	{Key: "chambray", Name: "Chambray Shirt", Category: "Tops", Brand: "J.Crew", Price: "£59", Image: "images/chambray.jpg", Materials: []service.Material{{Name: "Cotton"}}, Formality: "smart_casual", Swatch: "Light blue", Retailer: "End Clothing", Size: &service.Size{System: service.SizeChest, Value: "40"}},
	{Key: "dark-jeans", Name: "Dark Straight Jeans", Category: "Bottoms", Brand: "Levi's", Price: "£90", Image: "images/dark-jeans.jpg", Materials: []service.Material{{Name: "Cotton", Percent: pct(99)}, {Name: "Elastane", Percent: pct(1)}}, Formality: "casual", Swatch: "Navy", Retailer: "John Lewis", Size: waistLeg("32/32")},
	{Key: "levis", Name: "Levi's 501 Stack", Category: "Bottoms", Brand: "Levi's", Price: "£100", Image: "images/levis.jpg", Materials: []service.Material{{Name: "Cotton"}}, Threshold: 9, Formality: "casual", Swatch: "Blue", Size: waistLeg("32/32")},
	{Key: "tan-sneakers", Name: "Tan Leather Sneakers", Category: "Shoes", Brand: "Nike", Price: "£110", Image: "images/tan-sneakers.jpg", Materials: []service.Material{{Name: "Leather"}}, Formality: "smart_casual", Swatch: "Brown", Retailer: "Mr Porter", Size: ukShoe("9")},
	{Key: "court", Name: "White Court Sneakers", Category: "Shoes", Brand: "Puma", Price: "£75", Image: "images/court.jpg", Materials: []service.Material{{Name: "Leather"}}, Formality: "casual", Swatch: "White", Size: ukShoe("9")},
	{Key: "runners", Name: "Grey Runners", Category: "Shoes", Brand: "Nike", Price: "£95", Image: "images/runners.jpg", Materials: []service.Material{{Name: "Polyester"}, {Name: "Rubber"}}, Formality: "casual", Swatch: "Grey", Size: ukShoe("9")},
	{Key: "boots", Name: "Brown Work Boots", Category: "Shoes", Brand: "Red Wing", Price: "£320", Image: "images/boots.jpg", Materials: []service.Material{{Name: "Leather"}}, Formality: "smart_casual", Swatch: "Brown", Retailer: "Clutch Cafe", Size: ukShoe("8.5")},
	{Key: "briefcase", Name: "Navy Leather Briefcase", Category: "Accessories", Brand: "Antorini", Price: "£420", Image: "images/briefcase.jpg", Materials: []service.Material{{Name: "Leather"}}, Accessory: "Bag", Formality: "smart", Swatch: "Navy"},
	{Key: "cap", Name: "White Trucker Cap", Category: "Accessories", Brand: "Carhartt", Price: "£25", Image: "images/cap.jpg", Materials: []service.Material{{Name: "Cotton"}}, Accessory: "Hat", Seasons: []string{"summer"}, Formality: "casual", Swatch: "White"},
}

type ArchivedSeed struct {
	Item        ItemSeed
	Destination string
	Why         string
	Amount      string
	Note        string
	KeptDays    int
	LeftDaysAgo int
	Wears       int
}

var Archived = []ArchivedSeed{
	{
		Item:        ItemSeed{Key: "denim-jacket", Name: "Faded Denim Jacket", Category: "Outerwear", Brand: "Levi's", Price: "£80", Image: "images/bomber.jpg"},
		Destination: "sold", Why: "doesnt_fit", Amount: "£35", Note: "Sold on Vinted", KeptDays: 820, LeftDaysAgo: 21, Wears: 18,
	},
	{
		Item:        ItemSeed{Key: "striped-tee", Name: "Breton Striped Tee", Category: "Tops", Brand: "Saint James", Price: "£55", Image: "images/grey-tee.jpg", Pattern: "stripes"},
		Destination: "donated", Why: "not_my_style", KeptDays: 400, LeftDaysAgo: 30, Wears: 6,
	},
	{
		Item:        ItemSeed{Key: "old-runners", Name: "Worn-out Runners", Category: "Shoes", Brand: "Asics", Price: "£85", Image: "images/runners.jpg"},
		Destination: "recycled", Why: "worn_out", Note: "Shoe bank at the gym", KeptDays: 640, LeftDaysAgo: 12, Wears: 74,
	},
	{
		Item:        ItemSeed{Key: "linen-shirt", Name: "Linen Overshirt", Category: "Tops", Brand: "Arket", Price: "£69", Image: "images/chambray.jpg"},
		Destination: "returned", Why: "doesnt_fit", Amount: "£69", KeptDays: 9, LeftDaysAgo: 45, Wears: 0,
	},
	{
		Item: ItemSeed{Key: "canvas-cap", Name: "Canvas Cap", Category: "Accessories", Brand: "Patagonia", Price: "£30", Image: "images/cap.jpg", Accessory: "Hat"},
		Why:  "damaged", KeptDays: 300, LeftDaysAgo: 60, Wears: 22,
	},
	{
		Item:        ItemSeed{Key: "waxed-jacket", Name: "Vintage Waxed Jacket", Category: "Outerwear", Brand: "Barbour", Price: "£60", Image: "images/leather.jpg"},
		Destination: "sold", Why: "upgraded", Amount: "£95", Note: "Sold at the vintage fair", KeptDays: 540, LeftDaysAgo: 8, Wears: 34,
	},
	{
		Item:     ItemSeed{Key: "white-sneakers", Name: "Old White Sneakers", Category: "Shoes", Brand: "Adidas", Price: "£70", Image: "images/court.jpg"},
		KeptDays: 700, LeftDaysAgo: 75, Wears: 41,
	},
}

type RepairPhotoSeed struct {
	Stage string
	Image string
}

type RepairSeed struct {
	ItemKey     string
	Kind        string
	Description string
	Cost        string
	DoneBy      string
	DroppedAgo  int
	DueIn       *int
	DoneAgo     *int
	Photos      []RepairPhotoSeed
}

var Repairs = []RepairSeed{
	{
		ItemKey: "suit", Kind: "alteration", Description: "Take in the waist and shorten the sleeves", Cost: "£45", DoneBy: "Tailor Joe",
		DroppedAgo: 9, DueIn: days(-2),
	},
	{
		ItemKey: "boots", Kind: "shoe_repair", Description: "Resole with Vibram commando soles", Cost: "£85", DoneBy: "The Camden Cobbler",
		DroppedAgo: 3, DueIn: days(6),
	},
	{
		ItemKey: "leather", Kind: "cleaning", Description: "Specialist leather clean and condition", Cost: "£35", DoneBy: "Jeeves of Belgravia",
		DroppedAgo: 40, DoneAgo: days(33),
		Photos: []RepairPhotoSeed{{Stage: "before", Image: "images/leather.jpg"}, {Stage: "after", Image: "images/leather.jpg"}},
	},
	{
		ItemKey: "dark-jeans", Kind: "repair", Description: "Patch the inner-thigh blowout", Cost: "£18", DoneBy: "Denim Doctor",
		DroppedAgo: 20, DoneAgo: days(14),
		Photos: []RepairPhotoSeed{{Stage: "before", Image: "images/dark-jeans.jpg"}, {Stage: "after", Image: "images/dark-jeans.jpg"}},
	},
	{
		ItemKey: "tan-sneakers", Kind: "cleaning", Description: "Deep clean and recolour on holiday", Cost: "€24", DoneBy: "Sapataria Lisboa",
		DroppedAgo: 50, DoneAgo: days(48),
	},
	{
		ItemKey: "denim-jacket", Kind: "repair", Description: "Replace the broken top button", Cost: "£12", DoneBy: "Denim Doctor",
		DroppedAgo: 200, DoneAgo: days(196),
	},
}

func days(n int) *int {
	return &n
}

type WantSeed struct {
	Name      string
	Category  string
	Swatch    string
	Formality string
	Notes     string
}

var Wants = []WantSeed{
	{Name: "Navy chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual", Notes: "Slim, not skinny."},
	{Name: "Brown suede loafers", Category: "Shoes", Swatch: "Brown", Formality: "smart"},
	{Name: "Olive overshirt", Category: "Outerwear", Notes: "Something for spring evenings."},
}

var Occasions = []string{"Work", "Date", "Night out", "Friday prayer", "Casual"}

type ColourOverrideSeed struct {
	A, B    string
	Verdict string
}

var ColourOverrides = []ColourOverrideSeed{
	{A: "Black", B: "Navy", Verdict: "fine"},
	{A: "Green", B: "Red", Verdict: "fine"},
}

type CollectionSeed struct {
	Name     string
	Season   string
	Target   *int
	ItemKeys []string
}

var Collections = []CollectionSeed{
	{
		Name: "Autumn capsule", Season: "autumn", Target: days(10),
		ItemKeys: []string{"white-tee", "grey-tee", "chambray", "dark-jeans", "levis", "suit", "tan-sneakers", "boots", "bomber", "striped-tee"},
	},
	{Name: "Office week", ItemKeys: []string{"suit", "chambray", "white-tee", "leather", "dark-jeans", "boots"}},
}

var Outfits = []OutfitSeed{
	{Key: "market", Name: "Saturday Market Run", ItemKeys: []string{"bomber", "white-tee", "dark-jeans", "tan-sneakers"}, Tags: []string{"casual", "weekend"}, Seasons: []string{"autumn"}, WearCount: 4, LastDaysAgo: 0, Occasions: []string{"Casual"}},
	{Key: "office", Name: "Office Tuesday", ItemKeys: []string{"suit", "chambray", "boots"}, Tags: []string{"business casual", "work"}, Seasons: []string{"autumn", "winter"}, WearCount: 4, LastDaysAgo: 1, Occasions: []string{"Work", "Friday prayer"}},
	{Key: "gig", Name: "Gig Night", ItemKeys: []string{"leather", "grey-tee", "levis", "court"}, Tags: []string{"date night"}, Seasons: []string{"autumn", "winter"}, Favourite: true, WearCount: 2, LastDaysAgo: 3, Occasions: []string{"Night out", "Date"}},
	{Key: "cosy", Name: "Cosy Sunday", ItemKeys: []string{"cardigan", "grey-tee", "dark-jeans", "runners"}, Tags: []string{"weekend"}, Seasons: []string{"winter"}, WearCount: 2, LastDaysAgo: 5, Occasions: []string{"Casual"}},
	{Key: "brunch", Name: "Brunch with Sam", ItemKeys: []string{"chambray", "dark-jeans", "tan-sneakers", "briefcase"}, Tags: []string{"weekend"}, WearCount: 2, LastDaysAgo: 8, Occasions: []string{"Date"}},
	{Key: "park", Name: "Summer Park Day", ItemKeys: []string{"cat-tee", "levis", "court", "cap"}, Tags: []string{"casual"}, Seasons: []string{"summer"}, WearCount: 2, LastDaysAgo: 40, Occasions: []string{"Casual"}},
	{Key: "roast", Name: "Sunday Roast", ItemKeys: []string{"leather", "chambray", "levis", "boots"}, Tags: []string{"weekend"}, Seasons: []string{"autumn", "winter"}, WearCount: 3, LastDaysAgo: 44, Occasions: []string{"Casual"}},
	{Key: "commute", Name: "Rainy Commute", ItemKeys: []string{"leather", "chambray", "dark-jeans", "boots"}, Tags: []string{"business casual", "work", "rain"}, Seasons: []string{"autumn", "winter"}, WearCount: 5, LastDaysAgo: 52, Occasions: []string{"Work"}},
	{Key: "airport", Name: "Airport Comfy", ItemKeys: []string{"cardigan", "white-tee", "levis", "runners"}, Tags: []string{"travel"}, WearCount: 1, LastDaysAgo: 63},
}

var Calendar = buildCalendar(Outfits)

var Planned = []PlannedDaySeed{
	{OutfitKey: "office", DaysAhead: 1},
	{OutfitKey: "gig", DaysAhead: 2},
}

var YearExtras = []CalendarDaySeed{
	{OutfitKey: "gig", DaysAgo: 0, Worn: true},
	{OutfitKey: "roast", DaysAgo: 1, Worn: true},
	{OutfitKey: "gig", DaysAgo: 1, Worn: true},
	{OutfitKey: "market", DaysAgo: 3, Worn: true},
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
		if _, err := parsePriceMinor(item.Price); err != nil {
			return fmt.Errorf("item %q has invalid price: %w", item.Key, err)
		}
		for _, season := range item.Seasons {
			if season == "" {
				return fmt.Errorf("item %q has an empty season", item.Key)
			}
			if !validSeasons[season] {
				return fmt.Errorf("item %q has invalid season %q", item.Key, season)
			}
		}
		info, err := fs.Stat(imagesFS, item.Image)
		if err != nil {
			return fmt.Errorf("failed to find image for item %q: %w", item.Key, err)
		}
		if info.IsDir() {
			return fmt.Errorf("image path for item %q is a directory: %s", item.Key, item.Image)
		}
	}

	for _, archived := range Archived {
		key := archived.Item.Key
		if key == "" || itemKeys[key] {
			return fmt.Errorf("archived item has an empty or duplicate key %q", key)
		}
		itemKeys[key] = true
		if archived.Destination != "" && service.ArchiveDestinationLabel(archived.Destination) == "" {
			return fmt.Errorf("archived item %q has invalid destination %q", key, archived.Destination)
		}
		if archived.Why != "" && service.ArchiveWhyLabel(archived.Why) == "" {
			return fmt.Errorf("archived item %q has invalid why %q", key, archived.Why)
		}
		if archived.Amount != "" && !service.ArchiveTakesAmount(archived.Destination) {
			return fmt.Errorf("archived item %q has an amount without a sale or refund", key)
		}
		if archived.KeptDays < 0 || archived.LeftDaysAgo < 0 {
			return fmt.Errorf("archived item %q has negative days", key)
		}
	}

	for _, repair := range Repairs {
		if err := validateRepair(repair, itemKeys); err != nil {
			return err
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
			if tag != strings.ToLower(strings.TrimSpace(tag)) {
				return fmt.Errorf("outfit %q has invalid tag %q: must be lowercase", outfit.Key, tag)
			}
			if length := utf8.RuneCountInString(tag); length < 1 || length > 24 {
				return fmt.Errorf("outfit %q has invalid tag %q: must be 1 to 24 characters", outfit.Key, tag)
			}
		}
		for _, season := range outfit.Seasons {
			if season == "" {
				return fmt.Errorf("outfit %q has an empty season", outfit.Key)
			}
			if !validSeasons[season] {
				return fmt.Errorf("outfit %q has invalid season %q", outfit.Key, season)
			}
		}
	}

	occasionNames := make(map[string]bool, len(Occasions))
	for _, name := range Occasions {
		key := strings.ToLower(name)
		if occasionNames[key] {
			return fmt.Errorf("duplicate occasion %q", name)
		}
		occasionNames[key] = true
	}
	for _, outfit := range Outfits {
		for _, name := range outfit.Occasions {
			if !occasionNames[strings.ToLower(name)] {
				return fmt.Errorf("outfit %q has unknown occasion %q", outfit.Key, name)
			}
		}
	}

	for _, c := range Collections {
		if service.NormalizeCollectionName(c.Name) != c.Name || c.Name == "" {
			return fmt.Errorf("collection %q has an invalid name", c.Name)
		}
		if c.Season != "" && !validSeasons[c.Season] {
			return fmt.Errorf("collection %q has invalid season %q", c.Name, c.Season)
		}
		for _, key := range c.ItemKeys {
			if !itemKeys[key] {
				return fmt.Errorf("collection %q references unknown item %q", c.Name, key)
			}
		}
	}

	for _, want := range Wants {
		if want.Name == "" {
			return errors.New("want with empty name")
		}
		if want.Swatch != "" && !colours.Valid(want.Swatch) {
			return fmt.Errorf("want %q has invalid swatch %q", want.Name, want.Swatch)
		}
		if _, ok := formality.Rank(want.Formality); want.Formality != "" && !ok {
			return fmt.Errorf("want %q has invalid formality %q", want.Name, want.Formality)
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

	plannedDays := map[int]bool{InboxPlannedDaysAhead: true}
	for _, day := range Planned {
		if !outfitKeys[day.OutfitKey] {
			return fmt.Errorf("planned day references unknown outfit %q", day.OutfitKey)
		}
		if day.DaysAhead < 1 {
			return fmt.Errorf("planned day for outfit %q must be ahead of today, got %d", day.OutfitKey, day.DaysAhead)
		}
		if plannedDays[day.DaysAhead] {
			return fmt.Errorf("duplicate planned day %d days ahead", day.DaysAhead)
		}
		plannedDays[day.DaysAhead] = true
	}
	return nil
}

func validateRepair(repair RepairSeed, itemKeys map[string]bool) error {
	if !itemKeys[repair.ItemKey] {
		return fmt.Errorf("repair references unknown item %q", repair.ItemKey)
	}
	if service.RepairKindLabel(repair.Kind) == "" {
		return fmt.Errorf("repair on %q has invalid kind %q", repair.ItemKey, repair.Kind)
	}
	if repair.Cost != "" {
		if _, _, err := parseSeedMoney(repair.Cost); err != nil {
			return fmt.Errorf("repair on %q has invalid cost: %w", repair.ItemKey, err)
		}
	}
	if repair.DoneAgo != nil && *repair.DoneAgo > repair.DroppedAgo {
		return fmt.Errorf("repair on %q is done before it was dropped off", repair.ItemKey)
	}
	if len(repair.Photos) > service.MaxRepairPhotos {
		return fmt.Errorf("repair on %q has more than %d photos", repair.ItemKey, service.MaxRepairPhotos)
	}
	for _, photo := range repair.Photos {
		if photo.Stage != "before" && photo.Stage != "after" {
			return fmt.Errorf("repair on %q has invalid photo stage %q", repair.ItemKey, photo.Stage)
		}
		if _, err := fs.Stat(imagesFS, photo.Image); err != nil {
			return fmt.Errorf("failed to find repair photo for %q: %w", repair.ItemKey, err)
		}
	}
	return nil
}

func readImage(name string) ([]byte, error) {
	return fs.ReadFile(imagesFS, name)
}

func readCutout(image string) ([]byte, bool, error) {
	data, err := fs.ReadFile(imagesFS, fmt.Sprintf("images/cutouts/%s.webp", strings.TrimSuffix(path.Base(image), path.Ext(image))))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to read cut-out for %s: %w", image, err)
	}
	return data, true, nil
}

var Measurements = map[service.MeasurementKind]int{
	service.MeasureHeight:   1800,
	service.MeasureShoulder: 465,
	service.MeasureWeight:   85000,
}

func letter(v string) *service.Size {
	return &service.Size{System: service.SizeLetter, Value: v}
}

func waistLeg(v string) *service.Size {
	return &service.Size{System: service.SizeWaistLeg, Value: v}
}

func ukShoe(v string) *service.Size {
	return &service.Size{System: service.SizeUK, Value: v}
}

func pct(n int) *int {
	return &n
}
