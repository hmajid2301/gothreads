package pages

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type AskThreadPart struct {
	Text  string
	Items []service.Item
}

type AskThreadMessage struct {
	FromUser bool
	Parts    []AskThreadPart
}

type AskTone uint8

const (
	AskToneMint AskTone = iota
	AskToneInfo
	AskToneButter
	AskTonePink
)

type AskPrompt struct {
	Icon    string
	Title   string
	Detail  string
	Message string
	Tone    AskTone
}

type AskPageInput struct {
	Now           time.Time
	Prefill       string
	Prompts       []AskPrompt
	Pending       *AskPendingTurn
	Active        service.StylistConversation
	Messages      []AskThreadMessage
	Conversations []service.StylistConversation
}

type AskPendingTurn struct {
	Message string
	TurnID  uuid.UUID
}

func (in AskPageInput) Starting() bool {
	return in.Active.ID == uuid.Nil && in.Pending == nil
}

type AskStreamProseInput struct {
	ID   string
	Text string
	OOB  bool
}

type AskConversationListInput struct {
	Conversations []service.StylistConversation
	ActiveID      uuid.UUID
	Query         string
	Now           time.Time
}

func AskRenameErrorsID(id uuid.UUID) string {
	return fmt.Sprintf("ask-rename-errors-%s", id)
}

func askConversationRowID(id uuid.UUID) string {
	return fmt.Sprintf("ask-conversation-%s", id)
}

func askConversationValue(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func askHeading(active service.StylistConversation) string {
	if active.ID == uuid.Nil {
		return "New chat"
	}
	return active.Title
}

func askMessageText(m AskThreadMessage) string {
	var b strings.Builder
	for _, part := range m.Parts {
		b.WriteString(part.Text)
	}
	return b.String()
}

func askDeleteURL(id uuid.UUID, active bool) string {
	if active {
		return fmt.Sprintf("/ask/conversations/%s?active=true", id)
	}
	return fmt.Sprintf("/ask/conversations/%s", id)
}

func askConversationDate(t, now time.Time) string {
	t, now = t.UTC(), now.UTC()
	day := func(v time.Time) time.Time { return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC) }
	days := int(day(now).Sub(day(t)).Hours() / 24)
	switch {
	case days <= 0:
		return t.Format("15:04")
	case days == 1:
		return "Yesterday"
	case days < 7:
		return t.Format("Monday")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	default:
		return t.Format("2 Jan 2006")
	}
}

func askRowClass(active bool) string {
	if active {
		return "border-border bg-secondary shadow-sm flex items-center gap-1 rounded-btn border-2 py-1.5 pr-1.5 pl-3"
	}
	return "hover:bg-surface flex items-center gap-1 rounded-btn border-2 border-transparent py-1.5 pr-1.5 pl-3"
}

func askRowTitleClass(active bool) string {
	if active {
		return "text-ink block truncate text-sm font-semibold"
	}
	return "text-foreground block truncate text-sm font-semibold"
}

func askRowDateClass(active bool) string {
	if active {
		return "text-ink block text-xs"
	}
	return "text-muted-foreground block text-xs"
}

func askRowIconClass(active bool) string {
	if active {
		return "text-ink cursor-pointer rounded-lg px-1.5 py-1 text-sm hover:opacity-70"
	}
	return "text-muted-foreground hover:text-foreground hover:bg-card cursor-pointer rounded-lg px-1.5 py-1 text-sm"
}

func askPageData(prefill string) string {
	message, err := json.Marshal(prefill)
	if err != nil {
		message = []byte(`""`)
	}
	return fmt.Sprintf("{ message: %s, drawer: false }", message)
}

const askRecentLimit = 3

func askRecent(conversations []service.StylistConversation) []service.StylistConversation {
	return conversations[:min(len(conversations), askRecentLimit)]
}

func askGreeting(now time.Time) string {
	switch h := now.Hour(); {
	case h < 12:
		return "Morning! What are we dressing for?"
	case h < 18:
		return "Afternoon! What are we dressing for?"
	default:
		return "Evening! What are we dressing for?"
	}
}

func askPromptIconClass(tone AskTone) string {
	switch tone {
	case AskToneInfo:
		return "border-border bg-info text-ink flex size-9 shrink-0 items-center justify-center rounded-xl border-2 text-lg"
	case AskToneButter:
		return "border-border bg-highlight text-ink flex size-9 shrink-0 items-center justify-center rounded-xl border-2 text-lg"
	case AskTonePink:
		return "border-border bg-accent text-ink flex size-9 shrink-0 items-center justify-center rounded-xl border-2 text-lg"
	default:
		return "border-border bg-secondary text-ink flex size-9 shrink-0 items-center justify-center rounded-xl border-2 text-lg"
	}
}

func askScrimClass(drawerOnly bool) string {
	if drawerOnly {
		return "bg-ink/50 fixed inset-0 z-50"
	}
	return "bg-ink/50 fixed inset-0 z-50 lg:hidden"
}

func askCloseClass(drawerOnly bool) string {
	if drawerOnly {
		return "text-muted-foreground hover:text-foreground cursor-pointer px-1 text-lg"
	}
	return "text-muted-foreground hover:text-foreground cursor-pointer px-1 text-lg lg:hidden"
}

func askSidebarClass(drawerOnly bool) string {
	if drawerOnly {
		return "border-border bg-card fixed inset-y-0 left-0 z-50 flex w-80 max-w-4/5 -translate-x-full flex-col gap-3 overflow-y-auto border-r-3 p-4 transition-transform duration-200 data-open:translate-x-0"
	}
	return "border-border bg-card lg:rounded-card lg:shadow-card fixed inset-y-0 left-0 z-50 flex w-80 max-w-4/5 -translate-x-full flex-col gap-3 overflow-y-auto border-r-3 p-4 transition-transform duration-200 data-open:translate-x-0 lg:sticky lg:top-24 lg:bottom-auto lg:z-auto lg:w-72 lg:max-w-none lg:shrink-0 lg:translate-x-0 lg:overflow-visible lg:border-3"
}
