package components_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitToast(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.FromString("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"))
	piece := uuid.Must(uuid.FromString("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c"))

	tests := []struct {
		name    string
		ctx     func(ctx context.Context) context.Context
		comp    templ.Component
		want    []string
		notWant []string
	}{
		{
			name:    "plain toast",
			comp:    components.Toast("Item saved", components.ToastSuccess),
			want:    []string{`id="toast-container"`, `hx-swap-oob="true"`, `role="status"`, "ms: 5000", "Item saved", `aria-label="Dismiss"`},
			notWant: []string{"ms: 8000", "hx-post", "@mouseenter", "<a "},
		},
		{
			name: "post action",
			comp: components.ToastWithAction("Archived 2 items", components.ToastSuccess, components.ToastAction{
				Label: "Undo", PostURL: "/items/bulk", Vals: map[string]any{"action": "unarchive", "ids": []string{"a", "b"}},
			}),
			want: []string{
				`role="status"`, "ms: 8000", `@mouseenter="stop()"`, `@focusin="stop()"`, `@mouseleave="start()"`, `@focusout="start()"`,
				`<button type="button" hx-post="/items/bulk"`, `hx-vals="{&#34;action&#34;:&#34;unarchive&#34;,&#34;ids&#34;:[&#34;a&#34;,&#34;b&#34;]}"`,
				`hx-swap="none"`, ">Undo</button>",
			},
			notWant: []string{"ms: 5000", "<a "},
		},
		{
			name: "put action",
			comp: components.ToastWithAction("Swapped a piece", components.ToastSuccess, components.ToastAction{
				Label: "Undo", PutURL: "/calendar/entries/abc/items", Vals: map[string]any{"item_ids": []string{"a"}},
			}),
			want:    []string{`<button type="button" hx-put="/calendar/entries/abc/items"`, `hx-vals="{&#34;item_ids&#34;:[&#34;a&#34;]}"`, `hx-swap="none"`, ">Undo</button>"},
			notWant: []string{"hx-post", "<a "},
		},
		{
			name: "delete action",
			comp: components.ToastWithAction("Surprise!", components.ToastSuccess, components.ToastAction{
				Label: "Undo", DeleteURL: "/calendar/days/2026-12-25",
			}),
			want:    []string{`<button type="button" hx-delete="/calendar/days/2026-12-25"`, `hx-swap="none"`, ">Undo</button>"},
			notWant: []string{"hx-post", "hx-put", "<a "},
		},
		{
			name: "link action",
			comp: components.ToastWithAction("Restored", components.ToastSuccess, components.ToastAction{
				Label: "Open item", Href: "/items/abc",
			}),
			want:    []string{`role="status"`, "ms: 8000", `<a href="/items/abc"`, ">Open item</a>"},
			notWant: []string{"hx-post"},
		},
		{
			name: "update toast",
			comp: components.UpdateToast("/wardrobe?q=navy"),
			want: []string{
				`hx-swap-oob="beforeend:#update-toast-slot"`, `id="update-toast"`, `role="status"`, "Go Threads has been updated",
				`x-init="start(); updateShown = true"`, "ms: 0",
				`<a href="/wardrobe?q=navy" hx-boost="false" @click.prevent="location.reload()"`, ">Reload</a>",
			},
			notWant: []string{`id="toast-container"`, "hx-post", "ms: 8000"},
		},
		{
			name:    "plain toast does not mark the update as shown",
			comp:    components.Toast("Item saved", components.ToastSuccess),
			want:    []string{`x-init="start()"`},
			notWant: []string{"updateShown", `hx-boost="false"`, `id="update-toast"`},
		},
		{
			name:    "flash without message renders nothing",
			ctx:     func(ctx context.Context) context.Context { return ctx },
			notWant: []string{"role"},
		},
		{
			name: "flash item archived",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.ItemArchived, IDs: []uuid.UUID{id}})
			},
			want:    []string{"Item archived", `hx-post="/items/` + id.String() + `/unarchive"`, `hx-vals="{&#34;from&#34;:&#34;toast&#34;}"`, ">Undo</button>", "ms: 8000"},
			notWant: []string{"hx-swap-oob", `id="toast-container"`},
		},
		{
			name: "flash item restored",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.ItemRestored, IDs: []uuid.UUID{id}})
			},
			want:    []string{"Restored", `<a href="/items/` + id.String() + `"`, ">Open item</a>"},
			notWant: []string{"hx-post", "hx-swap-oob"},
		},
		{
			name: "flash item unarchived",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.ItemUnarchived, IDs: []uuid.UUID{id}})
			},
			want:    []string{"Item restored to your wardrobe", "ms: 5000"},
			notWant: []string{"hx-post", "<a "},
		},
		{
			name: "flash archive details saved",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.ItemArchiveSaved, IDs: []uuid.UUID{id}})
			},
			want:    []string{"Archive details saved", "ms: 5000"},
			notWant: []string{"hx-post", "<a ", "Undo"},
		},
		{
			name: "flash formality saved",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.FormalitySaved, N: 3})
			},
			want:    []string{"Saved formality for 3 items", "ms: 5000"},
			notWant: []string{"hx-post", "<a "},
		},
		{
			name: "flash formality review with nothing set",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.FormalitySaved})
			},
			want: []string{"Formality review saved"},
		},
		{
			name: "flash collection created",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.CollectionCreated, IDs: []uuid.UUID{id}})
			},
			want: []string{"Collection created"},
		},
		{
			name: "flash collection deleted",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.CollectionDeleted})
			},
			want: []string{"Collection deleted"},
		},
		{
			name: "flash import done links to the backup",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.ImportDone, IDs: []uuid.UUID{id}})
			},
			want: []string{"Wardrobe replaced from your import", "Download backup", fmt.Sprintf("/settings/import/%s/backup", id)},
		},
		{
			name: "flash stylist chat deleted",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.StylistChatDeleted})
			},
			want: []string{"Chat deleted"},
		},
		{
			name: "flash repair logged",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.RepairLogged})
			},
			want: []string{"Repair logged"},
		},
		{
			name: "flash repair updated",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.RepairUpdated})
			},
			want: []string{"Repair updated"},
		},
		{
			name: "flash repair deleted",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.RepairDeleted})
			},
			want: []string{"Repair deleted"},
		},
		{
			name: "flash photos shared",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.PhotosShared, N: 3})
			},
			want:    []string{"3 photos shared · analysing now", "ms: 5000"},
			notWant: []string{"hx-post", "<a "},
		},
		{
			name: "flash one photo shared",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.PhotosShared, N: 1})
			},
			want: []string{"1 photo shared · analysing now"},
		},
		{
			name: "flash photos shared with a skipped link",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.PhotosSharedNoLink, N: 2})
			},
			want: []string{"2 photos shared · analysing now. The shared link was skipped; import it separately."},
		},
		{
			name: "flash worn days updated offers undo",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.OutfitWornDaysUpdated, IDs: []uuid.UUID{id, piece}, N: 3})
			},
			want: []string{"Also updated 3 days you wore it", fmt.Sprintf(`hx-post="/outfits/%s/undo-edit"`, id), piece.String(), ">Undo</button>"},
		},
		{
			name: "flash one worn day names it",
			ctx: func(ctx context.Context) context.Context {
				ctx = clock.WithNow(ctx, time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC))
				return flash.WithMessage(ctx, flash.Message{Kind: flash.OutfitWornDaysUpdated, IDs: []uuid.UUID{id, piece}, N: 1, On: "2026-12-29"})
			},
			want: []string{"Also updated Tue 29, the day you wore it"},
		},
		{
			name: "flash outfit edit undone",
			ctx: func(ctx context.Context) context.Context {
				return flash.WithMessage(ctx, flash.Message{Kind: flash.OutfitEditUndone, N: 2})
			},
			want: []string{"Outfit and 2 days you wore it put back"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			comp := tt.comp
			if tt.ctx != nil {
				ctx = tt.ctx(ctx)
				comp = components.FlashToast(ctx)
			}

			var buf bytes.Buffer
			require.NoError(t, comp.Render(ctx, &buf))

			html := buf.String()
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
		})
	}
}
