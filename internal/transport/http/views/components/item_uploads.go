package components

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

const (
	uploadDockWindow   = 24 * time.Hour
	maxPastedPageBytes = 2 << 20
)

func dockTrigger(s uploadSummary, oob bool) string {
	switch {
	case oob && s.Active > 0:
		return "load, every 2s"
	case oob:
		return "load"
	default:
		return "every 2s"
	}
}

func recentRatingActivity(ratings []service.OutfitRatingActivity, now time.Time) []service.OutfitRatingActivity {
	cutoff := now.Add(-uploadDockWindow)
	var visible []service.OutfitRatingActivity
	for _, rating := range ratings {
		if isActiveUpload(service.ItemUploadStatus(rating.Status)) || rating.UpdatedAt.After(cutoff) {
			visible = append(visible, rating)
		}
	}
	return visible
}

func activityDockState(uploads uploadSummary, ratings []service.OutfitRatingActivity) (bool, int64) {
	active, latest := uploads.Active > 0, uploads.LatestUpdate
	for _, rating := range ratings {
		active = active || isActiveUpload(service.ItemUploadStatus(rating.Status))
		latest = max(latest, rating.UpdatedAt.UnixMilli())
	}
	return active, latest
}

func activityDockTrigger(active, oob bool) string {
	const ratingStarted = "outfit-rating-started from:body"
	if oob {
		if active {
			return "load, every 2s"
		}
		return "load"
	}
	if active {
		return fmt.Sprintf("every 2s, %s", ratingStarted)
	}
	return ratingStarted
}

func ratingActivityStatus(status string) string {
	switch status {
	case service.JobStatusPending, service.JobStatusQueued:
		return "Rating queued"
	case service.JobStatusProcessing:
		return "Rating…"
	case service.JobStatusCompleted:
		return "Rating ready"
	case service.JobStatusFailed:
		return "Rating failed"
	case service.JobStatusCancelled:
		return "Cancelled"
	default:
		return "Outfit rating"
	}
}

func ratingActivityURL(rating service.OutfitRatingActivity) string {
	if rating.IsDraft {
		return fmt.Sprintf("/outfits/%s/edit", rating.OutfitID)
	}
	return fmt.Sprintf("/outfits/%s", rating.OutfitID)
}

// hx-preserve keeps the link node across the dock's 2s poll so a click can't straddle a swap.
func ratingActivityLinkID(rating service.OutfitRatingActivity) string {
	if rating.IsDraft {
		return fmt.Sprintf("rating-open-%s-draft", rating.OutfitID)
	}
	return fmt.Sprintf("rating-open-%s", rating.OutfitID)
}

func rowActionClass(primary bool) string {
	if primary {
		return "bg-primary text-ink"
	}
	return "bg-card text-foreground"
}

func suggestPaste(u service.ItemUpload) bool {
	return u.Status == service.ItemUploadStatusNeedsHelp || u.FailReason == service.ImportFailBlocked || u.FailReason == service.ImportFailTimeout
}

type uploadSummary struct {
	Total        int
	Active       int
	Done         int
	Failed       int
	NeedsHelp    int
	Delayed      int
	Links        int
	Photos       int
	LatestUpdate int64
}

func (s uploadSummary) onlyPhotos() bool {
	return s.Total > 0 && s.Photos == s.Total
}

func (s uploadSummary) Title() string {
	switch {
	case s.Links > 0:
		return "Adding items"
	case s.onlyPhotos():
		return "Photos"
	default:
		return "Uploads"
	}
}

func (s uploadSummary) Headline() string {
	switch {
	case s.Active > 0:
		return fmt.Sprintf("processing %d of %d", s.Active, s.Total)
	case s.Delayed > 0:
		return fmt.Sprintf("%d delayed", s.Delayed)
	case s.NeedsHelp > 0 && s.Failed > 0:
		return fmt.Sprintf("%d done, %d failed, %d need your help", s.Total-s.Failed-s.NeedsHelp, s.Failed, s.NeedsHelp)
	case s.NeedsHelp > 0:
		return fmt.Sprintf("%d done, %d need your help", s.Total-s.NeedsHelp, s.NeedsHelp)
	case s.Failed > 0:
		return fmt.Sprintf("%d done, %d failed", s.Total-s.Failed, s.Failed)
	case s.onlyPhotos() && s.Total == 1:
		return "1 photo added"
	case s.onlyPhotos():
		return fmt.Sprintf("%d photos added", s.Total)
	case s.Total == 1:
		return "1 item ready"
	default:
		return fmt.Sprintf("%d items ready", s.Total)
	}
}

func dockUploads(uploads []service.ItemUpload, now time.Time) []service.ItemUpload {
	cutoff := now.Add(-uploadDockWindow)
	out := make([]service.ItemUpload, 0, len(uploads))
	for _, u := range uploads {
		if isActiveUpload(u.Status) || u.UpdatedAt.After(cutoff) {
			out = append(out, u)
		}
	}
	return out
}

func summariseUploads(uploads []service.ItemUpload) uploadSummary {
	s := uploadSummary{Total: len(uploads)}
	for _, u := range uploads {
		switch {
		case u.NeedsOperator:
			s.Delayed++
		case isActiveUpload(u.Status):
			s.Active++
		case u.Status == service.ItemUploadStatusFailed:
			s.Failed++
			s.Done++
		case u.Status == service.ItemUploadStatusNeedsHelp:
			s.NeedsHelp++
			s.Done++
		default:
			s.Done++
		}
		switch u.Kind {
		case service.ItemImportLinkJobKind:
			s.Links++
		case service.ItemPhotoJobKind:
			s.Photos++
		}
		if ms := u.UpdatedAt.UnixMilli(); ms > s.LatestUpdate {
			s.LatestUpdate = ms
		}
	}
	return s
}

func isActiveUpload(status service.ItemUploadStatus) bool {
	switch status {
	case service.ItemUploadStatusPending, service.ItemUploadStatusQueued, service.ItemUploadStatusProcessing, service.ItemUploadStatusRetrying:
		return true
	default:
		return false
	}
}

func progressWidth(s uploadSummary) string {
	if s.Total == 0 {
		return "w-0"
	}
	switch pct := s.Done * 100 / s.Total; {
	case pct >= 100:
		return "w-full"
	case pct >= 75:
		return "w-3/4"
	case pct >= 66:
		return "w-2/3"
	case pct >= 50:
		return "w-1/2"
	case pct >= 33:
		return "w-1/3"
	case pct >= 25:
		return "w-1/4"
	case pct > 0:
		return "w-1/6"
	default:
		return "w-1/12"
	}
}

func uploadTitle(u service.ItemUpload) string {
	if u.CreatedItem != nil && u.CreatedItem.Name != "" {
		return u.CreatedItem.Name
	}
	if u.Kind == service.ItemImportLinkJobKind {
		if parsed, err := url.Parse(u.SourceURL); err == nil && parsed.Host != "" {
			if slug := path.Base(strings.TrimSuffix(parsed.Path, "/")); slug != "." && slug != "/" && slug != "" {
				return fmt.Sprintf("%s · %s", parsed.Host, slug)
			}
			return parsed.Host
		}
		return u.SourceURL
	}
	return u.SourceFilename
}

func uploadDescription(u service.ItemUpload, now time.Time) string {
	switch {
	case u.NeedsOperator:
		return "Delayed. We'll keep checking."
	case u.Status == service.ItemUploadStatusRetrying:
		return "Retrying…"
	case u.Delayed(now):
		return "Taking longer than usual. We'll keep checking."
	}
	if u.Kind == service.ItemPhotoJobKind && u.Photo != nil {
		return photoDescription(u.Status, *u.Photo)
	}
	if u.Kind != service.ItemImportLinkJobKind {
		return statusDescription(u.Status)
	}
	if u.Status == service.ItemUploadStatusCompleted {
		if u.PhotoMissing {
			return "Added without a photo, add one when you review"
		}
		return "Done"
	}
	switch u.Stage {
	case service.ImportStageFetching:
		if u.Pasted {
			return "Reading pasted page…"
		}
		return "Fetching page…"
	case service.ImportStageReading:
		return "Reading details with AI, usually under 30s…"
	case service.ImportStageSavingPhoto:
		return "Saving photo…"
	case service.ImportStageDone:
		return "Done"
	}
	return "Waiting in queue…"
}

func canRetryImport(u service.ItemUpload) bool {
	return u.Kind == service.ItemImportLinkJobKind && !u.RetriedAs && !u.NeedsOperator &&
		(u.Status == service.ItemUploadStatusFailed || u.Status == service.ItemUploadStatusNeedsHelp)
}

func photoDescription(status service.ItemUploadStatus, photo service.ItemUploadPhoto) string {
	switch status {
	case service.ItemUploadStatusQueued:
		return "Waiting in queue…"
	case service.ItemUploadStatusProcessing:
		if photo.KeepBackground {
			return "Saving photo…"
		}
		return "Removing background…"
	case service.ItemUploadStatusCompleted:
		if photo.KeepBackground {
			return fmt.Sprintf("Added to %s, background kept", photo.ItemName)
		}
		return fmt.Sprintf("Added to %s", photo.ItemName)
	case service.ItemUploadStatusFailed:
		return "Photo failed"
	default:
		return "Uploading…"
	}
}

func uploadThumb(u service.ItemUpload) string {
	if u.Photo != nil {
		return u.Photo.PhotoURL
	}
	if u.CreatedItem != nil {
		return u.CreatedItem.ImageURL
	}
	return ""
}

func photoItemURL(u service.ItemUpload) string {
	if u.Photo == nil || u.Photo.ItemID == uuid.Nil {
		return ""
	}
	if u.Status != service.ItemUploadStatusCompleted && u.FailReason != service.ItemPhotoFailLimit && u.Photo.ExistingPhotoURL == "" {
		return ""
	}
	return fmt.Sprintf("/items/%s", u.Photo.ItemID)
}

func canRetryPhoto(u service.ItemUpload) bool {
	if u.FailReason == service.ItemPhotoFailLimit || u.FailReason == service.ItemPhotoFailItemDeleted || (u.Photo != nil && u.Photo.ExistingPhotoURL != "") {
		return false
	}
	return (u.Kind == service.ItemAnalyzeUploadJobKind || u.Kind == service.ItemPhotoJobKind) && !u.RetriedAs && !u.NeedsOperator &&
		(u.Status == service.ItemUploadStatusFailed || u.Status == service.ItemUploadStatusNeedsHelp)
}

func showUploadError(u service.ItemUpload) bool {
	return !u.NeedsOperator && u.ErrorMessage != "" && (u.Status == service.ItemUploadStatusFailed || u.Status == service.ItemUploadStatusNeedsHelp)
}
