package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

const ownedForDays = 400

type InboxItemSeed struct {
	Item            ItemSeed
	AcquiredDaysAgo int
}

type InWashSeed struct {
	ItemName string
	DaysAgo  int
}

type InboxStateSeed struct {
	Rule     string
	ItemName string
	State    string
	Action   string
}

var InboxItems = []InboxItemSeed{
	{
		Item:            ItemSeed{Key: "selvedge", Name: "Raw Selvedge Jeans", Category: "Bottoms", Brand: "A.P.C.", Price: "£150", Image: "images/dark-jeans.jpg", Threshold: defaultThreshold, Formality: "casual", Swatch: "Navy"},
		AcquiredDaysAgo: 75,
	},
	{
		Item:            ItemSeed{Key: "wheat-af1", Name: "Wheat Air Force 1", Category: "Shoes", Brand: "Nike", Price: "£115", Image: "images/tan-sneakers.jpg", Threshold: defaultThreshold, Formality: "casual", Swatch: "Brown"},
		AcquiredDaysAgo: 41,
	},
}

var InboxInWash = []InWashSeed{
	{ItemName: "White Crew Tee", DaysAgo: 7},
	{ItemName: "Chambray Shirt", DaysAgo: 8},
	{ItemName: "Levi's 501 Stack", DaysAgo: 6},
	{ItemName: "Grey Everyday Tee", DaysAgo: 6},
}

const (
	InboxPlannedOutfit    = "Rainy Commute"
	InboxPlannedOccasion  = "Smart"
	InboxPlannedDaysAhead = 4
	inboxQuietOutfit      = "office"
	inboxQuietDaysBack    = 100
)

var InboxStates = []InboxStateSeed{
	{Rule: service.RuleStuckWash, State: service.InsightCleared, Action: "marked_washed"},
	{Rule: service.RuleNeverWorn, ItemName: "Black Leather Jacket", State: service.InsightCleared, Action: "styled"},
	{Rule: service.RuleNeverWorn, ItemName: "Rust Bomber Jacket", State: service.InsightCleared, Action: "styled"},
	{Rule: service.RuleHighCPW, ItemName: "Red Top-Handle Bag", State: service.InsightDismissed},
	{Rule: service.RuleHighCPW, ItemName: "Graphic Cat Tee", State: service.InsightDismissed},
}

type LoadInboxInput struct {
	Pool   *pgxpool.Pool
	Photos PhotoStore
	UserID uuid.UUID
}

func LoadInbox(ctx context.Context, in LoadInboxInput) error {
	pool, userID := in.Pool, in.UserID
	if in.Photos == nil {
		return fmt.Errorf("failed to load inbox seed: photo store is nil")
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
	if _, err := pool.Exec(ctx, `UPDATE items SET created_at = created_at - make_interval(days => $2) WHERE user_id = $1`, userID, ownedForDays); err != nil {
		return fmt.Errorf("failed to backdate seed items: %w", err)
	}
	if err := insertInboxItems(ctx, in); err != nil {
		return err
	}
	for _, w := range InboxInWash {
		tag, err := pool.Exec(ctx, `UPDATE items SET in_wash = true, in_wash_since = now() - make_interval(days => $3) WHERE user_id = $1 AND name = $2`, userID, w.ItemName, w.DaysAgo)
		if err != nil {
			return fmt.Errorf("failed to put %q in the wash: %w", w.ItemName, err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("failed to put %q in the wash: item not found", w.ItemName)
		}
	}
	today := dateOnly(time.Now())
	if err := quietenOutfit(ctx, pool, today); err != nil {
		return err
	}
	if err := planInboxDay(ctx, in, today); err != nil {
		return err
	}
	return insertInboxStates(ctx, in, today)
}

func insertInboxItems(ctx context.Context, in LoadInboxInput) error {
	seeds := make([]ItemSeed, len(InboxItems))
	for i, s := range InboxItems {
		seeds[i] = s.Item
	}
	images, err := loadImages(seeds)
	if err != nil {
		return fmt.Errorf("failed to load inbox seed images: %w", err)
	}
	ids, err := insertItems(ctx, insertItemsInput{Queries: db.New(in.Pool), Photos: in.Photos, UserID: in.UserID, Images: images, Seeds: seeds})
	if err != nil {
		return err
	}
	for _, s := range InboxItems {
		if _, err := in.Pool.Exec(ctx, `UPDATE items SET acquired_on = current_date - $2::int WHERE id = $1`, ids[s.Item.Key], s.AcquiredDaysAgo); err != nil {
			return fmt.Errorf("failed to date %q: %w", s.Item.Key, err)
		}
	}
	return nil
}

// Moving the outfit's oldest wear out of the high_cpw window leaves the suit with few recent wears.
func quietenOutfit(ctx context.Context, pool *pgxpool.Pool, today time.Time) error {
	oldest := -1
	for _, day := range Calendar {
		if day.OutfitKey == inboxQuietOutfit && day.DaysAgo > oldest {
			oldest = day.DaysAgo
		}
	}
	if oldest < 0 {
		return fmt.Errorf("failed to find a wear of outfit %q", inboxQuietOutfit)
	}
	wears := store.NewWearStore(pool)
	from := today.AddDate(0, 0, -oldest)
	days, err := wears.ListOutfitDays(ctx, from, from)
	if err != nil {
		return fmt.Errorf("failed to list the wear %d days ago: %w", oldest, err)
	}
	if len(days) != 1 {
		return fmt.Errorf("failed to find the wear %d days ago: got %d entries", oldest, len(days))
	}
	if err := wears.ClearOutfitDay(ctx, from); err != nil {
		return fmt.Errorf("failed to clear the wear %d days ago: %w", oldest, err)
	}
	to := from.AddDate(0, 0, -inboxQuietDaysBack)
	if _, err := wears.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: to, OutfitID: days[0].OutfitID, Status: service.OutfitDayPlanned}); err != nil {
		return fmt.Errorf("failed to move the wear %d days ago: %w", oldest, err)
	}
	if _, err := wears.ConfirmOutfitDay(ctx, to); err != nil {
		return fmt.Errorf("failed to confirm the moved wear: %w", err)
	}
	return nil
}

func planInboxDay(ctx context.Context, in LoadInboxInput, today time.Time) error {
	pool := in.Pool
	var outfitID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM outfits WHERE user_id = $1 AND name = $2`, in.UserID, InboxPlannedOutfit).Scan(&outfitID); err != nil {
		return fmt.Errorf("failed to find outfit %q: %w", InboxPlannedOutfit, err)
	}
	occasion, err := store.NewOccasionStore(pool).EnsureOccasion(ctx, InboxPlannedOccasion)
	if err != nil {
		return fmt.Errorf("failed to add occasion %q: %w", InboxPlannedOccasion, err)
	}
	wears := store.NewWearStore(pool)
	day := today.AddDate(0, 0, InboxPlannedDaysAhead)
	if _, err := wears.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayPlanned}); err != nil {
		return fmt.Errorf("failed to plan %q: %w", InboxPlannedOutfit, err)
	}
	if err := wears.SetOutfitDayOccasions(ctx, day, []uuid.UUID{occasion.ID}); err != nil {
		return fmt.Errorf("failed to tag %q as %q: %w", InboxPlannedOutfit, InboxPlannedOccasion, err)
	}
	return nil
}

func insertInboxStates(ctx context.Context, in LoadInboxInput, today time.Time) error {
	states := store.NewInsightStateStore(in.Pool)
	for _, s := range InboxStates {
		key := fmt.Sprintf("%s:%s", s.Rule, today.AddDate(0, 0, -20).Format("2006-01-02"))
		if s.ItemName != "" {
			var id uuid.UUID
			if err := in.Pool.QueryRow(ctx, `SELECT id FROM items WHERE user_id = $1 AND name = $2`, in.UserID, s.ItemName).Scan(&id); err != nil {
				return fmt.Errorf("failed to find %q: %w", s.ItemName, err)
			}
			key = fmt.Sprintf("%s:%s", s.Rule, id)
			if s.Rule == service.RuleHighCPW {
				key = fmt.Sprintf("%s:%s", key, today.Format("2006-01"))
			}
		}
		if _, err := states.UpsertInsightState(ctx, service.InsightState{Key: key, Rule: s.Rule, State: s.State, Action: s.Action}); err != nil {
			return fmt.Errorf("failed to save insight state %q: %w", key, err)
		}
	}
	return nil
}
