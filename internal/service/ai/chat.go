package ai

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/openai/openai-go"
)

type ChatItem struct {
	ID         string
	Name       string
	Category   string
	Swatch     string
	Formality  string
	Seasons    []string
	InWash     bool
	AtRepair   bool
	WearCount  int
	Favourite  bool
}

type ChatDay struct {
	Date       string
	Status     string
	OutfitName string
	Occasions  []string
}

type ChatWant struct {
	Name      string
	Category  string
	Swatch    string
	Formality string
}

type ChatGap struct {
	Description string
	NewOutfits  int
}

type ChatContext struct {
	Wardrobe []ChatItem
	Calendar []ChatDay
	Weather  string
	Wishlist []ChatWant
	Gaps     []ChatGap
}

type ChatRole string

const (
	ChatRoleUser      ChatRole = "user"
	ChatRoleAssistant ChatRole = "assistant"
)

type ChatMessage struct {
	Role    ChatRole
	Content string
}

type ChatInput struct {
	Message string
	History []ChatMessage
	Context ChatContext
	Taste   string
}

type ChatEventKind int

const (
	ChatEventProse ChatEventKind = iota
	ChatEventOutfit
	ChatEventError
	ChatEventDone
)

type ChatEvent struct {
	Kind    ChatEventKind
	Text    string
	ItemIDs []uuid.UUID
	Err     error
}

type ChatStream struct {
	Events <-chan ChatEvent
}

var markerRe = regexp.MustCompile(`\[\[(?:outfit:)?[^\]]*\]\]`)

type markerParser struct {
	buf strings.Builder
}

func (p *markerParser) Write(s string) []ChatEvent {
	p.buf.WriteString(s)
	return p.drain(false)
}

func (p *markerParser) Flush() []ChatEvent {
	return p.drain(true)
}

func (p *markerParser) drain(flush bool) []ChatEvent {
	text := p.buf.String()
	var events []ChatEvent
	lastEnd := 0

	for _, loc := range markerRe.FindAllStringIndex(text, -1) {
		if before := text[lastEnd:loc[0]]; before != "" {
			events = append(events, ChatEvent{Kind: ChatEventProse, Text: before})
		}
		raw := text[loc[0]:loc[1]]
		if ids, ok := parseMarkerIDs(raw); ok && len(ids) > 1 {
			events = append(events, ChatEvent{Kind: ChatEventOutfit, ItemIDs: ids})
		} else {
			events = append(events, ChatEvent{Kind: ChatEventProse, Text: raw})
		}
		lastEnd = loc[1]
	}

	tail := text[lastEnd:]
	p.buf.Reset()
	if flush {
		if tail != "" {
			events = append(events, ChatEvent{Kind: ChatEventProse, Text: tail})
		}
	} else {
		p.buf.WriteString(tail)
	}
	return events
}

func SplitMarkers(text string) []ChatEvent {
	p := &markerParser{}
	return append(p.Write(text), p.Flush()...)
}

func parseMarkerIDs(raw string) ([]uuid.UUID, bool) {
	inner := strings.TrimSuffix(strings.TrimPrefix(raw, "[["), "]]")
	inner = strings.TrimPrefix(inner, "outfit:")
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return nil, false
	}
	parts := strings.Split(inner, ",")
	ids := make([]uuid.UUID, 0, len(parts))
	for _, part := range parts {
		id, err := uuid.FromString(strings.TrimSpace(part))
		if err != nil {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

const systemStylist = "You are a helpful fashion stylist. Answer from the user's actual wardrobe, calendar, weather, wishlist and gaps below. When you recommend a concrete outfit, reference it inline exactly as [[outfit: <id>,<id>,…]] using the item IDs from the wardrobe list, separated by commas. Only use that marker for a complete outfit of two or more items. When you mention a single item, write its name in bold followed by [[<id>]]."

func (c *AIClient) StreamChat(ctx context.Context, in ChatInput) (*ChatStream, error) {
	params := openai.ChatCompletionNewParams{
		Model:    c.textModel,
		Messages: chatMessages(in),
	}

	stream := c.client.Chat.Completions.NewStreaming(ctx, params)
	events := make(chan ChatEvent)
	ch := &ChatStream{Events: events}

	go func() {
		defer close(events)
		p := &markerParser{}
		for stream.Next() {
			for _, choice := range stream.Current().Choices {
				for _, ev := range p.Write(choice.Delta.Content) {
					if !send(ctx, events, ev) {
						return
					}
				}
			}
		}
		if err := stream.Err(); err != nil {
			if ctx.Err() != nil {
				return
			}
			send(ctx, events, ChatEvent{Kind: ChatEventError, Err: fmt.Errorf("failed to stream stylist reply: %w", err)})
			return
		}
		for _, ev := range p.Flush() {
			if !send(ctx, events, ev) {
				return
			}
		}
		send(ctx, events, ChatEvent{Kind: ChatEventDone})
	}()

	return ch, nil
}

func send(ctx context.Context, ch chan<- ChatEvent, ev ChatEvent) bool {
	select {
	case ch <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

func OutfitMarker(ids []uuid.UUID) string {
	raw := make([]string, 0, len(ids))
	for _, id := range ids {
		raw = append(raw, id.String())
	}
	return fmt.Sprintf("[[outfit: %s]]", strings.Join(raw, ","))
}

func chatMessages(in ChatInput) []openai.ChatCompletionMessageParamUnion {
	messages := make([]openai.ChatCompletionMessageParamUnion, 0, len(in.History)+2)
	messages = append(messages, openai.SystemMessage(systemStylist))
	for _, m := range in.History {
		if m.Content == "" {
			continue
		}
		switch m.Role {
		case ChatRoleUser:
			messages = append(messages, openai.UserMessage(m.Content))
		case ChatRoleAssistant:
			messages = append(messages, openai.AssistantMessage(m.Content))
		}
	}
	return append(messages, openai.UserMessage(chatUserMessage(in)))
}

func chatUserMessage(in ChatInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "USER MESSAGE: %s\n", in.Message)
	b.WriteString(tasteBlock(in.Taste))

	if len(in.Context.Wardrobe) > 0 {
		b.WriteString("\nWARDROBE:\n")
		for _, item := range in.Context.Wardrobe {
			status := ""
			if item.InWash {
				status = " (in wash)"
			} else if item.AtRepair {
				status = " (at repair)"
			}
			fmt.Fprintf(&b, "- ID %s: %s (%s, %s, %s)%s\n", item.ID, item.Name, item.Category, item.Swatch, item.Formality, status)
		}
	}

	if len(in.Context.Calendar) > 0 {
		b.WriteString("\nCALENDAR:\n")
		for _, day := range in.Context.Calendar {
			occasions := strings.Join(day.Occasions, ", ")
			fmt.Fprintf(&b, "- %s: %s %s\n", day.Date, day.Status, day.OutfitName)
			if occasions != "" {
				fmt.Fprintf(&b, "  occasions: %s\n", occasions)
			}
		}
	}

	if in.Context.Weather != "" {
		fmt.Fprintf(&b, "\nWEATHER: %s\n", in.Context.Weather)
	}

	if len(in.Context.Wishlist) > 0 {
		b.WriteString("\nWISHLIST:\n")
		for _, want := range in.Context.Wishlist {
			fmt.Fprintf(&b, "- %s (%s, %s, %s)\n", want.Name, want.Category, want.Swatch, want.Formality)
		}
	}

	if len(in.Context.Gaps) > 0 {
		b.WriteString("\nOUTFIT GAPS:\n")
		for _, gap := range in.Context.Gaps {
			fmt.Fprintf(&b, "- %s (+%d outfits)\n", gap.Description, gap.NewOutfits)
		}
	}

	return b.String()
}
