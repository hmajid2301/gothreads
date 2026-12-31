package pages

import (
	"fmt"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type homeBubbleKind int

const (
	homeBubbleNone homeBubbleKind = iota
	homeBubbleDressMe
	homeBubbleMakeOutfit
	homeBubbleWeather
	homeBubbleLocation
)

type homeBubble struct {
	kind  homeBubbleKind
	text  string
	short string
	said  string
	href  string
}

type homeGopher struct {
	variant components.DressedGopherVariant
	bubble  homeBubble
	label   string
}

func homeGopherFor(v HomeView) homeGopher {
	g := homeGopher{variant: homeGopherVariant(v)}
	switch {
	case v.Day == nil && v.Sentence.Outfit.State == service.SentenceNoOutfits:
		g.bubble = homeBubble{kind: homeBubbleMakeOutfit, text: "Make an outfit?", short: "Make an outfit?", href: "/outfits/new"}
	case v.Day == nil:
		g.bubble = homeBubble{kind: homeBubbleDressMe, text: "Dress me?", short: "Dress me?"}
	case v.Weather.Weather != nil:
		g.bubble = homeWeatherTurn(v)
	case v.Weather.Location == nil:
		g.bubble = homeBubble{kind: homeBubbleLocation, text: "Set your location", short: "Set your location", href: "/settings"}
	}
	g.label = homeGopherLabel(v, g)
	return g
}

func homeGopherVariant(v HomeView) components.DressedGopherVariant {
	return gopherVariant(v.Day != nil, v.Weather.Weather)
}

func gopherVariant(dressed bool, w *service.Weather) components.DressedGopherVariant {
	switch {
	case !dressed:
		return components.DressedGopherHanger
	case w == nil:
		return components.DressedGopherDressed
	case w.Wet():
		return components.DressedGopherRain
	case w.Code <= 1:
		return components.DressedGopherSun
	default:
		return components.DressedGopherDressed
	}
}

func homeWeatherTurn(v HomeView) homeBubble {
	raining := false
	for _, h := range service.HourHints(v.Weather.Hours, nil) {
		if !h.Hour.Time.After(v.Now) {
			raining = h.Rain
			continue
		}
		if h.Rain == raining {
			continue
		}
		at := h.Hour.Time.Format("3pm")
		emoji, said := "🌂", fmt.Sprintf("Dry from %s", at)
		if h.Rain {
			emoji, said = "☂️", fmt.Sprintf("Rain from %s", at)
		}
		return homeBubble{kind: homeBubbleWeather, text: fmt.Sprintf("%s %s", emoji, said), short: fmt.Sprintf("%s %s", emoji, at), said: said}
	}
	return homeBubble{}
}

func homeGopherLabel(v HomeView, g homeGopher) string {
	var sentences []string
	if v.Day == nil {
		sentences = append(sentences, "Your gopher holding an empty hanger: nothing planned for today yet")
	} else {
		subject := "Your gopher"
		switch g.variant {
		case components.DressedGopherRain:
			subject = "Your gopher under an umbrella,"
		case components.DressedGopherSun:
			subject = "Your gopher in sunglasses,"
		}
		outfit := fmt.Sprintf("today's outfit, %s", v.Day.OutfitName)
		if len(v.Day.Items) > 0 {
			var names strings.Builder
			for i, item := range v.Day.Items {
				names.WriteString(item.Name)
				names.WriteString(service.ListSep(i, len(v.Day.Items)))
			}
			outfit = fmt.Sprintf("today's outfit: %s", names.String())
		}
		sentences = append(sentences, fmt.Sprintf("%s wearing %s", subject, outfit))
	}
	if w := v.Weather.Weather; w != nil {
		_, condition := w.Condition()
		sentences = append(sentences, fmt.Sprintf("%s, up to %.0f°", condition, w.Units.Temp(w.TempMax)))
	}
	if g.bubble.said != "" {
		sentences = append(sentences, g.bubble.said)
	}
	return fmt.Sprintf("%s.", strings.Join(sentences, ". "))
}

func homeBubbleClass(kind homeBubbleKind) string {
	base := "text-ink border-border absolute flex items-center rounded-full border-2 px-3 py-1 text-sm font-semibold whitespace-nowrap shadow-sm -top-4 right-0 -rotate-3 sm:top-10 sm:right-full sm:-mr-2 sm:text-base"
	if homeBubbleActsAsButton(kind) {
		return fmt.Sprintf("bg-primary hover:bg-primary-hover group cursor-pointer %s", base)
	}
	return fmt.Sprintf("bg-highlight %s", base)
}

func homeBubbleActsAsButton(kind homeBubbleKind) bool {
	return kind == homeBubbleDressMe || kind == homeBubbleMakeOutfit
}

func homeBubbleTailClass(kind homeBubbleKind) string {
	base := "border-border absolute top-1/2 -right-1.5 size-3 -translate-y-1/2 rotate-45 border-t-2 border-r-2 max-sm:hidden"
	if homeBubbleActsAsButton(kind) {
		return fmt.Sprintf("bg-primary group-hover:bg-primary-hover %s", base)
	}
	return fmt.Sprintf("bg-highlight %s", base)
}
