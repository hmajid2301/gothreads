package pages

import (
	"fmt"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

var (
	slotNames  = [4]string{"Layer", "Top", "Bottom", "Shoes"}
	slotLabels = [4]string{"layer", "top", "bottom", "shoes"}
)

func slotChipClass(slot int) string {
	switch service.CoreSlot(slot) {
	case service.CoreOuter:
		return "bg-secondary text-ink border-border text-2xs absolute bottom-1.5 left-1.5 rounded-full border-2 px-2 font-semibold lg:hidden"
	case service.CoreTop:
		return "bg-accent text-ink border-border text-2xs absolute bottom-1.5 left-1.5 rounded-full border-2 px-2 font-semibold lg:hidden"
	case service.CoreBottom:
		return "bg-info text-ink border-border text-2xs absolute bottom-1.5 left-1.5 rounded-full border-2 px-2 font-semibold lg:hidden"
	default:
		return "bg-highlight text-ink border-border text-2xs absolute bottom-1.5 left-1.5 rounded-full border-2 px-2 font-semibold lg:hidden"
	}
}

func pieceBackdrop(item service.Item) string {
	if item.ImageURL == "" {
		return components.ItemBackdrop(item)
	}
	return components.PhotoBackdrop(components.PhotoBackdropInput{Luminance: item.ImageLuminance, Frame: components.PhotoFrameSolid})
}

// Measured cut-outs are transparent; multiply only hides the white background of other photos.
func pieceImgClass(item service.Item) string {
	if item.ImageLuminance != nil {
		return "photo-cutout"
	}
	return "mix-blend-multiply"
}

func glanceTileClass(item service.Item, planned bool) string {
	if planned {
		return fmt.Sprintf("border-border flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-md border-2 border-dashed %s", pieceBackdrop(item))
	}
	return fmt.Sprintf("border-border flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-md border-2 %s", pieceBackdrop(item))
}

func glanceEmptyClass(d glanceDay) string {
	if d.Today {
		return "bg-primary text-ink border-border text-2xs flex size-7 shrink-0 items-center justify-center rounded-full border-2 font-bold"
	}
	return "text-2xs flex size-7 shrink-0 items-center justify-center font-semibold"
}

func glanceWeekClass(open bool) string {
	if open {
		return "bg-highlight text-ink border-border flex flex-col gap-1 rounded-xl border-2 p-1.5 shadow-sm"
	}
	return "text-muted-foreground hover:bg-surface flex flex-col gap-1 rounded-xl border-2 border-transparent p-1.5"
}

func dayPickClass(selected bool) string {
	if selected {
		return "border-border bg-card shadow-sm"
	}
	return "border-transparent"
}

func dayPickName(day, today time.Time) string {
	if day.Equal(today) {
		return "Today"
	}
	return day.Format("Mon")
}

func dayPickDotClass(entries []service.OutfitDay, day, today time.Time) string {
	switch {
	case len(entries) == 0 && day.After(today):
		return "border-border-soft size-3 rounded-full border-2 border-dashed"
	case len(entries) == 0:
		return "size-3"
	case allPlanned(entries):
		return "border-border size-3 rounded-full border-2 border-dashed"
	default:
		return "bg-secondary border-border size-3 rounded-full border-2"
	}
}
