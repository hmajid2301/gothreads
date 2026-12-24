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
	TakeTurn(ctx context.Context, turnID uuid.UUID) (uuid.UUID, string, error)
	Stream(ctx context.Context, userID uuid.UUID, message string) (*ai.ChatStream, error)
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

	userID, message, err := h.service.TakeTurn(ctx, turnID)
	if err != nil {
		if errors.Is(err, service.ErrTurnNotFound) {
			h.close(w)
			return
		}
		h.logger.ErrorContext(ctx, "failed to take stylist turn", slog.Any("error", err))
		http.Error(w, "failed to take turn", http.StatusInternalServerError)
		return
	}

	stream, err := h.service.Stream(ctx, userID, message)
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

	for ev := range stream.Events {
		switch ev.Kind {
		case ai.ChatEventProse:
			if err := writeComponent(w, ctx, pages.AskProse(ev.Text)); err != nil {
				return
			}
		case ai.ChatEventOutfit:
			items, err := h.items.ListItemsByID(ctx, ev.ItemIDs)
			if err != nil || len(items) == 0 {
				continue
			}
			if err := writeComponent(w, ctx, pages.AskOutfitCard(items)); err != nil {
				return
			}
		case ai.ChatEventError:
			if err := writeComponent(w, ctx, pages.AskProse("Sorry, I couldn't answer that right now. Try again in a moment.")); err != nil {
				return
			}
		case ai.ChatEventDone:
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
