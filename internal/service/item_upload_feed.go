package service

import "fmt"

type ItemUploadFeedEventType string

const (
	ItemUploadFeedEventCompleted ItemUploadFeedEventType = "completed"
	ItemUploadFeedEventFailed    ItemUploadFeedEventType = "failed"
)

type ItemUploadFeedEvent struct {
	Type    ItemUploadFeedEventType
	Upload  ItemUpload
	Message string
}

type ItemUploadFeedUpdate struct {
	Uploads []ItemUpload
	Events  []ItemUploadFeedEvent
}

func BuildItemUploadFeedUpdate(previousByID map[string]ItemUpload, current []ItemUpload) ItemUploadFeedUpdate {
	update := ItemUploadFeedUpdate{Uploads: current}

	for _, upload := range current {
		previous, ok := previousByID[upload.ID.String()]
		if !ok || previous.Status == upload.Status {
			continue
		}

		switch upload.Status {
		case ItemUploadStatusCompleted:
			message := fmt.Sprintf("%s added to wardrobe", upload.SourceFilename)
			if upload.CreatedItem != nil && upload.CreatedItem.Name != "" {
				message = fmt.Sprintf("%s added to wardrobe", upload.CreatedItem.Name)
			}
			update.Events = append(update.Events, ItemUploadFeedEvent{
				Type:    ItemUploadFeedEventCompleted,
				Upload:  upload,
				Message: message,
			})
		case ItemUploadStatusFailed:
			update.Events = append(update.Events, ItemUploadFeedEvent{
				Type:    ItemUploadFeedEventFailed,
				Upload:  upload,
				Message: fmt.Sprintf("%s failed", upload.SourceFilename),
			})
		}
	}

	return update
}

func HaveItemUploadsChanged(previousByID map[string]ItemUpload, current []ItemUpload) bool {
	if len(previousByID) != len(current) {
		return true
	}

	for _, upload := range current {
		previous, ok := previousByID[upload.ID.String()]
		if !ok {
			return true
		}
		if previous.Status != upload.Status || !previous.UpdatedAt.Equal(upload.UpdatedAt) || previous.ErrorMessage != upload.ErrorMessage {
			return true
		}
	}

	return false
}
