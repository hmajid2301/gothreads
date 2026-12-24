package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

type Styler interface {
	StreamChat(ctx context.Context, in ai.ChatInput) (*ai.ChatStream, error)
}

type StylistCalendar interface {
	ListRange(ctx context.Context, from, to time.Time) ([]OutfitDay, error)
}

type StylistWeather interface {
	Forecast(ctx context.Context) (map[string]Weather, error)
}

type StylistWishlist interface {
	ListWants(ctx context.Context) ([]Want, error)
}

type StylistGaps interface {
	Gaps(ctx context.Context, scope GapScope) (GapsResult, error)
}

type StylistServiceInput struct {
	Items    ItemLister
	Calendar StylistCalendar
	Weather  StylistWeather
	Wishlist StylistWishlist
	Gaps     StylistGaps
	Styler   Styler
	Now      func() time.Time
}

const stylistTurnTTL = 5 * time.Minute

var ErrTurnNotFound = errors.New("turn not found")

type stylistTurn struct {
	userID    uuid.UUID
	message   string
	expiresAt time.Time
}

type StylistService struct {
	items    ItemLister
	calendar StylistCalendar
	weather  StylistWeather
	wishlist StylistWishlist
	gaps     StylistGaps
	styler   Styler
	now      func() time.Time

	mu    sync.Mutex
	turns map[uuid.UUID]stylistTurn
}

func NewStylistService(in StylistServiceInput) *StylistService {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	return &StylistService{
		items:    in.Items,
		calendar: in.Calendar,
		weather:  in.Weather,
		wishlist: in.Wishlist,
		gaps:     in.Gaps,
		styler:   in.Styler,
		now:      now,
		turns:    make(map[uuid.UUID]stylistTurn),
	}
}

func (s *StylistService) BuildContext(ctx context.Context, userID uuid.UUID) (ai.ChatContext, error) {
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return ai.ChatContext{}, fmt.Errorf("failed to list items for stylist: %w", err)
	}

	wardrobe := make([]ai.ChatItem, 0, len(items))
	for _, item := range items {
		if item.Archived || item.IsDraft {
			continue
		}
		wardrobe = append(wardrobe, ai.ChatItem{
			ID:        item.ID.String(),
			Name:      item.Name,
			Category:  item.Category,
			Swatch:    item.ColorSwatch,
			Formality: item.Formality,
			Seasons:   item.Seasons,
			InWash:    item.InWash,
			AtRepair:  item.AtRepair,
			WearCount: item.WearCount,
			Favourite: item.Favourite,
		})
	}
	if len(wardrobe) == 0 {
		return ai.ChatContext{}, ErrEmptyWardrobe
	}

	var calendar []ai.ChatDay
	if s.calendar != nil {
		from := s.now()
		days, err := s.calendar.ListRange(ctx, from, from.Add(7*24*time.Hour))
		if err != nil {
			return ai.ChatContext{}, fmt.Errorf("failed to list calendar for stylist: %w", err)
		}
		for _, day := range days {
			calendar = append(calendar, mapChatDay(day))
		}
	}

	weather := ""
	if s.weather != nil {
		forecast, err := s.weather.Forecast(ctx)
		if err != nil {
			return ai.ChatContext{}, fmt.Errorf("failed to get forecast for stylist: %w", err)
		}
		weather = weatherSummary(forecast)
	}

	var wishlist []ai.ChatWant
	if s.wishlist != nil {
		wants, err := s.wishlist.ListWants(ctx)
		if err != nil {
			return ai.ChatContext{}, fmt.Errorf("failed to list wants for stylist: %w", err)
		}
		for _, want := range wants {
			wishlist = append(wishlist, ai.ChatWant{Name: want.Name, Category: want.Category})
		}
	}

	var gaps []ai.ChatGap
	if s.gaps != nil {
		result, err := s.gaps.Gaps(ctx, GapScope{UserID: userID})
		if err != nil {
			return ai.ChatContext{}, fmt.Errorf("failed to list gaps for stylist: %w", err)
		}
		for _, gap := range result.Gaps {
			gaps = append(gaps, ai.ChatGap{Description: gap.Name, NewOutfits: gap.NewOutfits})
		}
	}

	return ai.ChatContext{Wardrobe: wardrobe, Calendar: calendar, Weather: weather, Wishlist: wishlist, Gaps: gaps}, nil
}

func (s *StylistService) BeginTurn(ctx context.Context, userID uuid.UUID, message string) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create stylist turn: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.sweepExpiredLocked(now)
	s.turns[id] = stylistTurn{userID: userID, message: message, expiresAt: now.Add(stylistTurnTTL)}
	return id, nil
}

func (s *StylistService) TakeTurn(ctx context.Context, turnID uuid.UUID) (uuid.UUID, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepExpiredLocked(s.now())

	turn, ok := s.turns[turnID]
	if !ok {
		return uuid.Nil, "", ErrTurnNotFound
	}
	delete(s.turns, turnID)
	return turn.userID, turn.message, nil
}

func (s *StylistService) sweepExpiredLocked(now time.Time) {
	for id, turn := range s.turns {
		if !turn.expiresAt.After(now) {
			delete(s.turns, id)
		}
	}
}

func (s *StylistService) Stream(ctx context.Context, userID uuid.UUID, message string) (*ai.ChatStream, error) {
	chatCtx, err := s.BuildContext(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.styler.StreamChat(ctx, ai.ChatInput{Message: message, Context: chatCtx})
}

func mapChatDay(day OutfitDay) ai.ChatDay {
	occasions := make([]string, 0, len(day.Occasions))
	for _, occasion := range day.Occasions {
		occasions = append(occasions, occasion.Name)
	}
	return ai.ChatDay{
		Date:       day.Day.Format("2006-01-02"),
		Status:     string(day.Status),
		OutfitName: day.OutfitName,
		Occasions:  occasions,
	}
}

func weatherSummary(forecast map[string]Weather) string {
	var b strings.Builder
	for _, day := range slices.Sorted(maps.Keys(forecast)) {
		weather := forecast[day]
		_, label := weather.Condition()
		fmt.Fprintf(&b, "%s: %s %d–%d°C (%d%% rain)\n", day, label, int(weather.TempMin), int(weather.TempMax), weather.PrecipChance)
	}
	return b.String()
}
