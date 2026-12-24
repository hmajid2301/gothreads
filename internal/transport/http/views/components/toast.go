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
	if !ok || len(m.IDs) == 0 {
		return flashToast{}, false
	}
	id := m.IDs[0]
	switch m.Kind {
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
	}
	return flashToast{}, false
}

func toastData(hasAction bool) string {
	ms := toastPlainMS
	if hasAction {
		ms = toastActionMS
	}
	return fmt.Sprintf(`{ show: true, ms: %d, timer: null, `+
		`start() { clearTimeout(this.timer); this.timer = setTimeout(() => this.dismiss(), this.ms) }, `+
		`stop() { clearTimeout(this.timer) }, `+
		`dismiss() { this.stop(); this.show = false; setTimeout(() => this.$el.remove(), 300) } }`, ms)
}
