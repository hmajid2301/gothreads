package pages

import (
	"fmt"
	"strings"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

const (
	CleanoutErrorsID = "cleanout-errors"
	CleanoutStatusID = "cleanout-status"
)

type CleanoutView struct {
	Deck   *service.CleanoutDeck
	Scopes []service.CleanoutScopeOption
}

type cleanoutChoice struct {
	Decision string
	Label    string
	Key      string
	KeyLabel string
}

var cleanoutChoices = []cleanoutChoice{
	{Decision: service.CleanoutKeep, Label: "Keep", Key: "k", KeyLabel: "K"},
	{Decision: service.CleanoutSell, Label: "Sell", Key: "s", KeyLabel: "S"},
	{Decision: service.CleanoutDonate, Label: "Donate", Key: "d", KeyLabel: "D"},
	{Decision: service.CleanoutRepair, Label: "Repair", Key: "r", KeyLabel: "R"},
}

const cleanoutDeckData = `{
	x: 0, y: 0, sx: 0, sy: 0, dragging: false, touch: false, scrolls: false,
	init() { this.measure() },
	measure() { this.scrolls = document.documentElement.scrollHeight > window.innerHeight },
	get dir() {
		const ax = Math.abs(this.x), ay = Math.abs(this.y), far = Math.max(ax, ay);
		if (far < 60 || Math.min(ax, ay) * 1.5 > far) return '';
		if (ax > ay) return this.x < 0 ? 'keep' : 'sell';
		if (this.touch && this.scrolls) return '';
		return this.y < 0 ? 'donate' : 'repair';
	},
	down(e) {
		if (e.pointerType === 'mouse' && e.button !== 0) return;
		this.dragging = true; this.touch = e.pointerType !== 'mouse'; this.sx = e.clientX; this.sy = e.clientY;
		try { e.currentTarget.setPointerCapture(e.pointerId) } catch {}
	},
	move(e) {
		if (!this.dragging) return;
		this.x = e.clientX - this.sx; this.y = e.clientY - this.sy;
	},
	up() {
		if (!this.dragging) return;
		const d = this.dir;
		this.dragging = false; this.x = 0; this.y = 0;
		if (d) this.$refs[d].click();
	},
	cancel() { this.dragging = false; this.x = 0; this.y = 0; },
	key(e) {
		if (!this.$root.isConnected || e.defaultPrevented || e.repeat || e.ctrlKey || e.metaKey || e.altKey) return;
		if (e.target.closest?.('input, textarea, select, [contenteditable], dialog[open]')) return;
		const d = { k: 'keep', s: 'sell', d: 'donate', r: 'repair', ArrowRight: 'skip' }[e.key.length === 1 ? e.key.toLowerCase() : e.key];
		if (!d || !this.$refs[d]) return;
		e.preventDefault();
		this.$refs[d].click();
	},
}`

const cleanoutCardStyle = "dragging ? `transform: translate(${x}px, ${y}px) rotate(${x / 18}deg)` : ''"

func cleanoutScopeVals(scope service.CleanoutScope) map[string]string {
	switch {
	case scope.NotWornMonths > 0:
		return map[string]string{"scope": "not_worn"}
	case scope.Category != "":
		return map[string]string{"scope": "category", "category": scope.Category}
	default:
		return map[string]string{"scope": "all"}
	}
}

type cleanoutDecisionValsInput struct {
	Deck     service.CleanoutDeck
	Card     service.CleanoutCard
	Decision string
}

func cleanoutDecisionVals(in cleanoutDecisionValsInput) map[string]string {
	return map[string]string{
		"session_id": in.Deck.Session.ID.String(),
		"item_id":    in.Card.Item.ID.String(),
		"decision":   in.Decision,
	}
}

func cleanoutSessionVals(deck service.CleanoutDeck) map[string]string {
	return map[string]string{"session_id": deck.Session.ID.String()}
}

func cleanoutTally(tally map[string]int) string {
	parts := make([]string, len(cleanoutChoices))
	for i, c := range cleanoutChoices {
		parts[i] = fmt.Sprintf("%s %d", c.Label, tally[c.Decision])
	}
	return strings.Join(parts, " · ")
}

func cleanoutProgress(deck service.CleanoutDeck) string {
	return fmt.Sprintf("%d of %d", deck.Decided()+1, deck.Total)
}

func cleanoutStatus(v CleanoutView) string {
	if v.Deck == nil {
		return ""
	}
	if card, ok := v.Deck.Current(); ok {
		return fmt.Sprintf("%s: %s", cleanoutProgress(*v.Deck), card.Item.Name)
	}
	return fmt.Sprintf("That's the lot. %s", cleanoutTally(v.Deck.Tally))
}

func cleanoutWears(n int) string {
	switch n {
	case 0:
		return "Never worn"
	case 1:
		return "1 wear"
	default:
		return fmt.Sprintf("%d wears", n)
	}
}

func cleanoutLastWorn(last, today time.Time) string {
	if last.Year() == today.Year() {
		return last.Format("2 Jan")
	}
	return last.Format("2 Jan 2006")
}

func cleanoutCardSubtitle(item service.Item) string {
	return strings.Join(nonEmpty(item.Brand, item.Category), " · ")
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func cleanoutChoiceClass(decision string) string {
	switch decision {
	case service.CleanoutKeep:
		return "border-border bg-secondary text-ink shadow-btn hover:shadow-btn-hover active:shadow-btn-active rounded-btn flex cursor-pointer flex-col items-center justify-center gap-1 border-3 px-2 py-3 text-base font-bold transition-all duration-150 ease-out hover:-translate-x-0.5 hover:-translate-y-0.5 active:translate-x-0.5 active:translate-y-0.5"
	case service.CleanoutSell:
		return "border-border bg-primary text-ink shadow-btn hover:shadow-btn-hover active:shadow-btn-active rounded-btn flex cursor-pointer flex-col items-center justify-center gap-1 border-3 px-2 py-3 text-base font-bold transition-all duration-150 ease-out hover:-translate-x-0.5 hover:-translate-y-0.5 active:translate-x-0.5 active:translate-y-0.5"
	case service.CleanoutDonate:
		return "border-border bg-accent text-ink shadow-btn hover:shadow-btn-hover active:shadow-btn-active rounded-btn flex cursor-pointer flex-col items-center justify-center gap-1 border-3 px-2 py-3 text-base font-bold transition-all duration-150 ease-out hover:-translate-x-0.5 hover:-translate-y-0.5 active:translate-x-0.5 active:translate-y-0.5"
	default:
		return "border-border bg-info text-ink shadow-btn hover:shadow-btn-hover active:shadow-btn-active rounded-btn flex cursor-pointer flex-col items-center justify-center gap-1 border-3 px-2 py-3 text-base font-bold transition-all duration-150 ease-out hover:-translate-x-0.5 hover:-translate-y-0.5 active:translate-x-0.5 active:translate-y-0.5"
	}
}

func cleanoutStickerClass(decision string) string {
	switch decision {
	case service.CleanoutKeep:
		return "border-border bg-secondary text-ink shadow-sm -rotate-6 rounded-full border-3 px-4 py-1 text-lg font-bold"
	case service.CleanoutSell:
		return "border-border bg-primary text-ink shadow-sm rotate-6 rounded-full border-3 px-4 py-1 text-lg font-bold"
	case service.CleanoutDonate:
		return "border-border bg-accent text-ink shadow-sm -rotate-3 rounded-full border-3 px-4 py-1 text-lg font-bold"
	default:
		return "border-border bg-info text-ink shadow-sm rotate-3 rounded-full border-3 px-4 py-1 text-lg font-bold"
	}
}

func cleanoutCostPerWear(card service.CleanoutCard) string {
	if card.CostPerWear == nil {
		return ""
	}
	return components.MoneyPerWear(*card.CostPerWear)
}
