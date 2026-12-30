package components

import (
	"context"
	"fmt"

	"gothreads/internal/transport/http/flash"
)

type flashToast struct {
	message string
	kind    ToastType
	action  *ToastAction
}

func flashToastFor(ctx context.Context) (flashToast, bool) {
	m, ok := flash.FromContext(ctx)
	if !ok {
		return flashToast{}, false
	}
	if m.Kind == flash.FormalitySaved {
		if m.N == 0 {
			return flashToast{message: "Formality review saved", kind: ToastSuccess}, true
		}
		noun := "items"
		if m.N == 1 {
			noun = "item"
		}
		return flashToast{message: fmt.Sprintf("Saved formality for %d %s", m.N, noun), kind: ToastSuccess}, true
	}
	if m.Kind == flash.CollectionDeleted {
		return flashToast{message: "Collection deleted", kind: ToastSuccess}, true
	}
	if m.Kind == flash.StylistChatDeleted {
		return flashToast{message: "Chat deleted", kind: ToastSuccess}, true
	}
	if m.Kind == flash.RepairLogged {
		return flashToast{message: "Repair logged", kind: ToastSuccess}, true
	}
	if m.Kind == flash.RepairUpdated {
		return flashToast{message: "Repair updated", kind: ToastSuccess}, true
	}
	if m.Kind == flash.PhotosShared {
		return flashToast{message: photosSharedMessage(m.N), kind: ToastSuccess}, true
	}
	if m.Kind == flash.PhotosSharedNoLink {
		return flashToast{message: fmt.Sprintf("%s. The shared link was skipped; import it separately.", photosSharedMessage(m.N)), kind: ToastSuccess}, true
	}
	if m.Kind == flash.RepairDeleted {
		return flashToast{message: "Repair deleted", kind: ToastSuccess}, true
	}
	if m.Kind == flash.OutfitReused {
		return flashToast{message: "You already had this outfit, so we opened it instead of making a copy", kind: ToastSuccess}, true
	}
	if m.Kind == flash.OutfitSaved {
		return flashToast{message: "Saved to Outfits", kind: ToastSuccess}, true
	}
	if m.Kind == flash.OutfitUnsaved {
		return flashToast{message: "Removed from saved. Its worn days stay on your calendar", kind: ToastSuccess}, true
	}
	if m.Kind == flash.OutfitReusedPlanFailed {
		return flashToast{message: "We opened your existing outfit, but couldn't add it to the calendar", kind: ToastWarning}, true
	}
	if len(m.IDs) == 0 {
		return flashToast{}, false
	}
	id := m.IDs[0]
	switch m.Kind {
	case flash.OutfitReusedPlanned:
		return flashToast{message: "Added your existing outfit to the calendar", kind: ToastSuccess, action: &ToastAction{
			Label: "Open outfit", Href: fmt.Sprintf("/outfits/%s", id),
		}}, true
	case flash.ItemArchived:
		return flashToast{message: "Item archived", kind: ToastSuccess, action: &ToastAction{
			Label: "Undo", PostURL: fmt.Sprintf("/items/%s/unarchive", id), Vals: map[string]any{"from": "toast"},
		}}, true
	case flash.ItemRestored:
		return flashToast{message: "Restored", kind: ToastSuccess, action: &ToastAction{
			Label: "Open item", Href: fmt.Sprintf("/items/%s", id),
		}}, true
	case flash.ItemUnarchived:
		return flashToast{message: "Item restored to your wardrobe", kind: ToastSuccess}, true
	case flash.ItemArchiveSaved:
		return flashToast{message: "Archive details saved", kind: ToastSuccess}, true
	case flash.RepairCollected:
		return flashToast{message: "Collected", kind: ToastSuccess}, true
	case flash.CollectionCreated:
		return flashToast{message: "Collection created", kind: ToastSuccess}, true
	case flash.ImportDone:
		return flashToast{message: "Wardrobe replaced from your import", kind: ToastSuccess, action: &ToastAction{
			Label: "Download backup", Href: fmt.Sprintf("/settings/import/%s/backup", id),
		}}, true
	}
	return flashToast{}, false
}

// The slot keeps hx-preserve so the toast survives boosted navigation, which swaps the whole body after OOB swaps.
const (
	UpdateToastID     = "update-toast"
	UpdateToastSlotID = "update-toast-slot"
)

func toastData(p toastProps) string {
	ms := toastPlainMS
	switch {
	case p.sticky:
		ms = 0
	case p.action != nil:
		ms = toastActionMS
	}
	return fmt.Sprintf(`{ show: true, ms: %d, timer: null, `+
		`start() { clearTimeout(this.timer); if (this.ms) this.timer = setTimeout(() => this.dismiss(), this.ms) }, `+
		`stop() { clearTimeout(this.timer) }, `+
		`dismiss() { this.stop(); this.show = false; setTimeout(() => this.$el.remove(), 300) } }`, ms)
}

func toastInit(p toastProps) string {
	if p.onShow == "" {
		return "start()"
	}
	return fmt.Sprintf("start(); %s", p.onShow)
}

func photosSharedMessage(n int) string {
	noun := "photos"
	if n == 1 {
		noun = "photo"
	}
	return fmt.Sprintf("%d %s shared · analysing now", n, noun)
}
