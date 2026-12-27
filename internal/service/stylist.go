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

	"gothreads/internal/clock"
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
	Store    StylistStore
	Taste    TastePrompter
	Now      func() time.Time
}

const (
	stylistTurnTTL         = 5 * time.Minute
	stylistHistoryLimit    = 10
	stylistTranscriptLimit = 50
	stylistSidebarLimit    = 100
	stylistTitleLength     = 60
)

var ErrTurnNotFound = errors.New("turn not found")

var stylistChatDisclosure = AIDisclosure{
	Summary: "threads sees your wardrobe, calendar, wishlist, this week's weather and your taste notes",
	Sends: []string{
		"Item names, categories, colours, formality, seasons, wear counts and whether each piece is in the wash or at repair.",
		"Your calendar for the next 7 days.",
		"The weather forecast for your saved location.",
		"Your wishlist and wardrobe gaps.",
		fmt.Sprintf("Your last %d messages in this chat.", stylistHistoryLimit),
		tasteSends,
	},
	NotSent: []string{"Photos of any kind.", "Your other chats."},
}

type BeginTurnInput struct {
	UserID         uuid.UUID
	ConversationID uuid.UUID
	Latest         bool
	Message        string
}

type StylistTurn struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	ConversationID  uuid.UUID
	MessageID       uuid.UUID
	Message         string
	NewConversation bool
}

type SaveReplyInput struct {
	UserID         uuid.UUID
	ConversationID uuid.UUID
	Parts          []StylistPart
}

type stylistTurn struct {
	turn      StylistTurn
	expiresAt time.Time
}

type StylistService struct {
	items    ItemLister
	calendar StylistCalendar
	weather  StylistWeather
	wishlist StylistWishlist
	gaps     StylistGaps
	styler   Styler
	store    StylistStore
	taste    TastePrompter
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
		store:    in.Store,
		taste:    in.Taste,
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
		from := clock.TodayAt(s.now(), clock.Location(ctx))
		days, err := s.calendar.ListRange(ctx, from, from.AddDate(0, 0, 7))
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

func (s *StylistService) BeginTurn(ctx context.Context, in BeginTurnInput) (StylistTurn, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return StylistTurn{}, fmt.Errorf("failed to create stylist turn: %w", err)
	}

	conversationID, created, err := s.resolveConversation(ctx, in)
	if err != nil {
		return StylistTurn{}, err
	}

	msg, err := s.store.AddMessage(ctx, AddStylistMessageInput{
		UserID:         in.UserID,
		ConversationID: conversationID,
		Role:           StylistRoleUser,
		Parts:          []StylistPart{{Kind: StylistPartProse, Text: in.Message}},
	})
	if err != nil {
		return StylistTurn{}, fmt.Errorf("failed to save stylist question: %w", err)
	}

	turn := StylistTurn{
		ID:              id,
		UserID:          in.UserID,
		ConversationID:  conversationID,
		MessageID:       msg.ID,
		Message:         in.Message,
		NewConversation: created,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.sweepExpiredLocked(now)
	s.turns[id] = stylistTurn{turn: turn, expiresAt: now.Add(stylistTurnTTL)}
	return turn, nil
}

func (s *StylistService) resolveConversation(ctx context.Context, in BeginTurnInput) (uuid.UUID, bool, error) {
	if in.ConversationID != uuid.Nil {
		return in.ConversationID, false, nil
	}
	if in.Latest {
		latest, err := s.store.LatestConversation(ctx, in.UserID)
		if err == nil {
			return latest.ID, false, nil
		}
		if !errors.Is(err, ErrConversationNotFound) {
			return uuid.Nil, false, fmt.Errorf("failed to find latest stylist conversation: %w", err)
		}
	}
	conversation, err := s.store.CreateConversation(ctx, in.UserID, conversationTitle(in.Message))
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("failed to start stylist conversation: %w", err)
	}
	return conversation.ID, true, nil
}

func (s *StylistService) TakeTurn(ctx context.Context, turnID uuid.UUID) (StylistTurn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepExpiredLocked(s.now())

	pending, ok := s.turns[turnID]
	if !ok {
		return StylistTurn{}, ErrTurnNotFound
	}
	delete(s.turns, turnID)
	return pending.turn, nil
}

func (s *StylistService) sweepExpiredLocked(now time.Time) {
	for id, pending := range s.turns {
		if !pending.expiresAt.After(now) {
			delete(s.turns, id)
		}
	}
}

func (s *StylistService) Stream(ctx context.Context, turn StylistTurn) (*ai.ChatStream, error) {
	chatCtx, err := s.BuildContext(ctx, turn.UserID)
	if err != nil {
		return nil, err
	}

	// One extra row so the window still holds 10 prior messages once this turn's question is dropped.
	recent, err := s.store.ListMessages(ctx, ListStylistMessagesInput{
		UserID: turn.UserID, ConversationID: turn.ConversationID, Limit: stylistHistoryLimit + 1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load stylist history: %w", err)
	}

	return s.styler.StreamChat(ctx, ai.ChatInput{
		Message: turn.Message,
		History: chatHistory(recent, turn.MessageID),
		Context: chatCtx,
		Taste:   promptTaste(ctx, s.taste),
	})
}

func (s *StylistService) SaveReply(ctx context.Context, in SaveReplyInput) error {
	if len(in.Parts) == 0 {
		return nil
	}
	if _, err := s.store.AddMessage(ctx, AddStylistMessageInput{
		UserID: in.UserID, ConversationID: in.ConversationID, Role: StylistRoleAssistant, Parts: in.Parts,
	}); err != nil {
		return fmt.Errorf("failed to save stylist reply: %w", err)
	}
	return nil
}

func (s *StylistService) LatestConversation(ctx context.Context, userID uuid.UUID) (StylistConversation, error) {
	conversation, err := s.store.LatestConversation(ctx, userID)
	if err != nil {
		return StylistConversation{}, fmt.Errorf("failed to open the latest stylist chat: %w", err)
	}
	return conversation, nil
}

func (s *StylistService) Conversation(ctx context.Context, userID, id uuid.UUID) (StylistConversation, []StylistMessage, error) {
	conversation, err := s.store.GetConversation(ctx, userID, id)
	if err != nil {
		return StylistConversation{}, nil, fmt.Errorf("failed to open stylist chat: %w", err)
	}
	messages, err := s.store.ListMessages(ctx, ListStylistMessagesInput{UserID: userID, ConversationID: id, Limit: stylistTranscriptLimit})
	if err != nil {
		return StylistConversation{}, nil, fmt.Errorf("failed to load stylist chat messages: %w", err)
	}
	for i := range messages {
		messages[i].Parts = splitProseMarkers(messages[i].Parts)
	}
	return conversation, messages, nil
}

// Older replies kept [[<id>,…]] markers as literal prose, or saved single-item mentions as
// one-item outfits. Both are re-split with the current marker rules.
func splitProseMarkers(parts []StylistPart) []StylistPart {
	out := make([]StylistPart, 0, len(parts))
	addProse := func(text string) {
		if n := len(out); n > 0 && out[n-1].Kind == StylistPartProse {
			out[n-1].Text += text
			return
		}
		out = append(out, StylistPart{Kind: StylistPartProse, Text: text})
	}
	for _, part := range parts {
		switch {
		case part.Kind == StylistPartOutfit && len(part.ItemIDs) == 1:
			addProse(fmt.Sprintf(" [[%s]]", part.ItemIDs[0]))
		case part.Kind == StylistPartProse:
			for _, ev := range ai.SplitMarkers(part.Text) {
				if ev.Kind == ai.ChatEventOutfit {
					out = append(out, StylistPart{Kind: StylistPartOutfit, ItemIDs: ev.ItemIDs})
				} else {
					addProse(ev.Text)
				}
			}
		default:
			out = append(out, part)
		}
	}
	return out
}

func (s *StylistService) ListConversations(ctx context.Context, userID uuid.UUID, query string) ([]StylistConversation, error) {
	conversations, err := s.store.ListConversations(ctx, ListConversationsInput{UserID: userID, Query: query, Limit: stylistSidebarLimit})
	if err != nil {
		return nil, fmt.Errorf("failed to load stylist chats: %w", err)
	}
	return conversations, nil
}

func (s *StylistService) RenameConversation(ctx context.Context, in RenameConversationInput) (StylistConversation, error) {
	conversation, err := s.store.RenameConversation(ctx, in)
	if err != nil {
		return StylistConversation{}, fmt.Errorf("failed to rename stylist chat: %w", err)
	}
	return conversation, nil
}

func (s *StylistService) DeleteConversation(ctx context.Context, userID, id uuid.UUID) error {
	if err := s.store.DeleteConversation(ctx, userID, id); err != nil {
		return fmt.Errorf("failed to delete stylist chat: %w", err)
	}
	return nil
}

func chatHistory(messages []StylistMessage, skip uuid.UUID) []ai.ChatMessage {
	history := make([]ai.ChatMessage, 0, len(messages))
	for _, m := range messages {
		if m.ID == skip {
			continue
		}
		var b strings.Builder
		for _, part := range m.Parts {
			switch part.Kind {
			case StylistPartProse:
				b.WriteString(part.Text)
			case StylistPartOutfit:
				if len(part.ItemIDs) > 0 {
					b.WriteString(ai.OutfitMarker(part.ItemIDs))
				}
			}
		}
		role := ai.ChatRoleUser
		if m.Role == StylistRoleAssistant {
			role = ai.ChatRoleAssistant
		}
		history = append(history, ai.ChatMessage{Role: role, Content: b.String()})
	}
	if len(history) > stylistHistoryLimit {
		history = history[len(history)-stylistHistoryLimit:]
	}
	return history
}

func conversationTitle(message string) string {
	title := strings.Join(strings.Fields(message), " ")
	runes := []rune(title)
	if len(runes) <= stylistTitleLength {
		return title
	}
	cut := string(runes[:stylistTitleLength])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:!?-") + "…"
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
		fmt.Fprintf(&b, "%s: %s %s (%d%% rain)\n", day, label, weather.Range(), weather.PrecipChance)
	}
	return b.String()
}
