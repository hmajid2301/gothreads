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
		Item:            ItemSeed{Key: "cable-knit", Name: "Cream Cable Knit", Category: "Tops", Brand: "Arket", Price: "£79", Image: "images/poncho.jpg", Threshold: defaultThreshold, Seasons: []string{"autumn", "winter"}, Formality: "casual", Swatch: "Beige", Pattern: "knit"},
		AcquiredDaysAgo: 75,
	},
	{
		Item:            ItemSeed{Key: "marl-tee", Name: "Grey Marl Pocket Tee", Category: "Tops", Brand: "COS", Price: "£25", Image: "images/grey-tee.jpg", Threshold: defaultThreshold, Formality: "casual", Swatch: "Grey"},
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
	InboxPlannedOutfit    = "Office Tuesday"
	InboxPlannedDaysAhead = 4
)

var InboxStates = []InboxStateSeed{
	{Rule: service.RuleStuckWash, State: service.InsightCleared, Action: "marked_washed"},
	{Rule: service.RuleHighCPW, ItemName: "Navy Check Suit", State: service.InsightCleared, Action: "planned"},
	{Rule: service.RuleNeverWorn, ItemName: "Rust Bomber Jacket", State: service.InsightCleared, Action: "styled"},
}

func LoadInbox(ctx context.Context, pool *pgxpool.Pool, photos PhotoStore, userID uuid.UUID) error {
	if photos == nil {
		return fmt.Errorf("failed to load inbox seed: photo store is nil")
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
	if _, err := pool.Exec(ctx, `UPDATE items SET created_at = created_at - make_interval(days => $2) WHERE user_id = $1`, userID, ownedForDays); err != nil {
		return fmt.Errorf("failed to backdate seed items: %w", err)
	}
	if err := insertInboxItems(ctx, pool, photos, userID); err != nil {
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
	if err := planInboxDay(ctx, pool, userID, today); err != nil {
		return err
	}
	return insertInboxStates(ctx, pool, userID, today)
}

func insertInboxItems(ctx context.Context, pool *pgxpool.Pool, photos PhotoStore, userID uuid.UUID) error {
	seeds := make([]ItemSeed, len(InboxItems))
	for i, s := range InboxItems {
		seeds[i] = s.Item
	}
	images, err := loadImages(seeds)
	if err != nil {
		return fmt.Errorf("failed to load inbox seed images: %w", err)
	}
	ids, err := insertItems(ctx, insertItemsInput{Queries: db.New(pool), Photos: photos, UserID: userID, Images: images, Seeds: seeds})
	if err != nil {
		return err
	}
	for _, s := range InboxItems {
		if _, err := pool.Exec(ctx, `UPDATE items SET acquired_on = current_date - $2::int WHERE id = $1`, ids[s.Item.Key], s.AcquiredDaysAgo); err != nil {
			return fmt.Errorf("failed to date %q: %w", s.Item.Key, err)
		}
	}
	return nil
}

func planInboxDay(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, today time.Time) error {
	var outfitID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM outfits WHERE user_id = $1 AND name = $2`, userID, InboxPlannedOutfit).Scan(&outfitID); err != nil {
		return fmt.Errorf("failed to find outfit %q: %w", InboxPlannedOutfit, err)
	}
	if _, err := store.NewWearStore(pool).SetOutfitDay(ctx, service.SetOutfitDayParams{
		Day: today.AddDate(0, 0, InboxPlannedDaysAhead), OutfitID: outfitID, Status: service.OutfitDayPlanned,
	}); err != nil {
		return fmt.Errorf("failed to plan %q: %w", InboxPlannedOutfit, err)
	}
	return nil
}

func insertInboxStates(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, today time.Time) error {
	states := store.NewInsightStateStore(pool)
	for _, s := range InboxStates {
		key := fmt.Sprintf("%s:%s", s.Rule, today.AddDate(0, 0, -20).Format("2006-01-02"))
		if s.ItemName != "" {
			var id uuid.UUID
			if err := pool.QueryRow(ctx, `SELECT id FROM items WHERE user_id = $1 AND name = $2`, userID, s.ItemName).Scan(&id); err != nil {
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
