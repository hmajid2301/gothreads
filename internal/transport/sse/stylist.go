package sse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/pages"
)

type StylistService interface {
	TakeTurn(ctx context.Context, turnID uuid.UUID) (service.StylistTurn, error)
	Stream(ctx context.Context, turn service.StylistTurn) (*ai.ChatStream, error)
	SaveReply(ctx context.Context, in service.SaveReplyInput) error
}

type StylistItems interface {
	ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]service.Item, error)
}

type StylistStreamHandler struct {
	logger  *slog.Logger
	service StylistService
	items   StylistItems
}

func NewStylistStreamHandler(logger *slog.Logger, service StylistService, items StylistItems) *StylistStreamHandler {
	return &StylistStreamHandler{logger: logger, service: service, items: items}
}

func (h *StylistStreamHandler) Stream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	turnID, err := uuid.FromString(r.URL.Query().Get("turn"))
	if err != nil {
		http.Error(w, "invalid turn", http.StatusBadRequest)
		return
	}

	turn, err := h.service.TakeTurn(ctx, turnID)
	if err != nil {
		if errors.Is(err, service.ErrTurnNotFound) {
			h.close(w)
			return
		}
		h.logger.ErrorContext(ctx, "failed to take stylist turn", slog.Any("error", err))
		http.Error(w, "failed to take turn", http.StatusInternalServerError)
		return
	}

	stream, err := h.service.Stream(ctx, turn)
	if err != nil {
		if errors.Is(err, service.ErrEmptyWardrobe) {
			h.writeSingle(w, ctx, pages.AskProse("Add some items to your wardrobe before asking for outfit ideas."))
			return
		}
		h.logger.ErrorContext(ctx, "failed to stream stylist", slog.Any("error", err))
		http.Error(w, "failed to stream", http.StatusInternalServerError)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	SetHeaders(w)
	flusher.Flush()

	reply := &stylistReply{}
	run := &proseRun{turnID: turn.ID}
	// The request context is gone once the client disconnects, so the partial reply is saved on a detached one.
	defer h.saveReply(context.WithoutCancel(ctx), turn, reply)

	for ev := range stream.Events {
		switch ev.Kind {
		case ai.ChatEventProse:
			reply.prose(ev.Text)
			if err := writeComponent(w, ctx, run.add(ev.Text)); err != nil {
				return
			}
		case ai.ChatEventOutfit:
			items, err := h.items.ListItemsByID(ctx, ev.ItemIDs)
			if err != nil || len(items) == 0 {
				continue
			}
			reply.outfit(items)
			run.end()
			if err := writeComponent(w, ctx, pages.AskOutfitCard(items)); err != nil {
				return
			}
		case ai.ChatEventError:
			run.end()
			if err := writeComponent(w, ctx, pages.AskProse("Sorry, I couldn't answer that right now. Try again in a moment.")); err != nil {
				return
			}
		case ai.ChatEventDone:
			h.saveReply(context.WithoutCancel(ctx), turn, reply)
			if err := writeDone(w); err != nil {
				return
			}
			flusher.Flush()
			return
		}
		flusher.Flush()
	}

	_ = writeDone(w)
	flusher.Flush()
}

func (h *StylistStreamHandler) saveReply(ctx context.Context, turn service.StylistTurn, reply *stylistReply) {
	if reply.saved {
		return
	}
	reply.saved = true
	if err := h.service.SaveReply(ctx, service.SaveReplyInput{
		UserID: turn.UserID, ConversationID: turn.ConversationID, Parts: reply.parts,
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to save stylist reply", slog.Any("error", err))
	}
}

type stylistReply struct {
	parts []service.StylistPart
	saved bool
}

func (r *stylistReply) prose(text string) {
	if n := len(r.parts); n > 0 && r.parts[n-1].Kind == service.StylistPartProse {
		r.parts[n-1].Text += text
		return
	}
	r.parts = append(r.parts, service.StylistPart{Kind: service.StylistPartProse, Text: text})
}

func (r *stylistReply) outfit(items []service.Item) {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	r.parts = append(r.parts, service.StylistPart{Kind: service.StylistPartOutfit, ItemIDs: ids})
}

// Markdown markers get split across chunks, so each run of prose is re-rendered whole and
// swapped out-of-band over the element its first chunk appended.
type proseRun struct {
	turnID uuid.UUID
	n      int
	text   string
	open   bool
}

func (p *proseRun) add(chunk string) templ.Component {
	first := !p.open
	if first {
		p.n++
		p.text = ""
		p.open = true
	}
	p.text += chunk
	return pages.AskStreamProse(pages.AskStreamProseInput{
		ID:   fmt.Sprintf("ask-prose-%s-%d", p.turnID, p.n),
		Text: p.text,
		OOB:  !first,
	})
}

func (p *proseRun) end() {
	p.open = false
}

func (h *StylistStreamHandler) writeSingle(w http.ResponseWriter, ctx context.Context, component templ.Component) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return
	}
	SetHeaders(w)
	flusher.Flush()
	if err := writeComponent(w, ctx, component); err != nil {
		return
	}
	_ = writeDone(w)
	flusher.Flush()
}

func (h *StylistStreamHandler) close(w http.ResponseWriter) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return
	}
	SetHeaders(w)
	flusher.Flush()
	_ = writeDone(w)
	flusher.Flush()
}

func writeComponent(w io.Writer, ctx context.Context, component templ.Component) error {
	payload, err := renderSSEComponent(ctx, component)
	if err != nil {
		return fmt.Errorf("failed to render stylist component: %w", err)
	}
	return WriteMessage(w, payload)
}

func writeDone(w io.Writer) error {
	if _, err := fmt.Fprint(w, "event: done\ndata: \n\n"); err != nil {
		return fmt.Errorf("failed to write stylist done event: %w", err)
	}
	return nil
}
