package sse

import (
	"bytes"
	"context"
	"fmt"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func (h *ItemHandler) renderUploadEventHTML(ctx context.Context, previousByID map[string]service.ItemUpload, current []service.ItemUpload) (string, error) {
	return renderUploadEventsHTML(ctx, previousByID, current)
}

func renderUploadEventsHTML(ctx context.Context, previousByID map[string]service.ItemUpload, current []service.ItemUpload) (string, error) {
	update := service.BuildItemUploadFeedUpdate(previousByID, current)

	var buf bytes.Buffer
	if err := components.ItemUploadQueuePanelOOB(update.Uploads).Render(ctx, &buf); err != nil {
		return "", fmt.Errorf("failed to render upload queue panel: %w", err)
	}

	completed := false
	for _, event := range update.Events {
		switch event.Type {
		case service.ItemUploadFeedEventCompleted:
			completed = true
			if err := components.Toast(event.Message, components.ToastSuccess).Render(ctx, &buf); err != nil {
				return "", fmt.Errorf("failed to render completed upload toast: %w", err)
			}
		case service.ItemUploadFeedEventFailed, service.ItemUploadFeedEventNeedsHelp:
			if err := components.Toast(event.Message, components.ToastWarning).Render(ctx, &buf); err != nil {
				return "", fmt.Errorf("failed to render failed upload toast: %w", err)
			}
		}
	}

	if completed {
		if err := components.UploadCompletedSignal().Render(ctx, &buf); err != nil {
			return "", fmt.Errorf("failed to render upload completion signal: %w", err)
		}
	}

	return buf.String(), nil
}

func uploadsChanged(previousByID map[string]service.ItemUpload, current []service.ItemUpload) bool {
	return haveUploadsChanged(previousByID, current)
}

func haveUploadsChanged(previousByID map[string]service.ItemUpload, current []service.ItemUpload) bool {
	return service.HaveItemUploadsChanged(previousByID, current)
}
