package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
)

const (
	photoProcessing = "processing"
	photoDone       = "done"
	photoFailed     = "failed"

	maxInlinePhotoBytes = 4 << 20
	maxInlineTotalBytes = 8 << 20
)

var (
	errTooManyPhotos    = fmt.Errorf("too many photos: send at most %d per call", service.MaxItemPhotos)
	errPhotoTooLarge    = fmt.Errorf("photo too large: image_base64 photos must be at most %d MiB decoded; use url for larger images", maxInlinePhotoBytes>>20)
	errPhotosTooLarge   = fmt.Errorf("photos too large in total: send at most %d MiB of image_base64 per call; use url for larger images", maxInlineTotalBytes>>20)
	errUnsupportedImage = errors.New("unsupported image type: send a JPEG, PNG, WebP or AVIF")
	errPhotoSource      = errors.New("each photo needs exactly one of image_base64 or url")
	errPhotoFetchFailed = errors.New("failed to fetch photo: check the url is a public image link")
	errPhotoBase64      = errors.New("image_base64 is not valid base64")
	errPhotoUnreadable  = errors.New("photo could not be read: send a complete JPEG, PNG, WebP or AVIF")
	errPhotoURLTooLarge = fmt.Errorf("photo too large: url images must be at most %d MiB", service.MaxProductImageBytes>>20)
	errPhotoPixels      = fmt.Errorf("photo too large: at most %d megapixels", imageprocessing.MaxUploadPixels/1_000_000)
	errPhotoMaybeQueued = errors.New("photo may have been queued: check get_item before sending it again")
	errPhotoStalled     = errors.New("photo processing stalled: check get_item before sending it again")
)

var photosHelp = fmt.Sprintf(
	"photos (up to %d per call; an item holds at most %d photos besides its cover, counting photos still processing) each take image_base64 "+
		"(JPEG, PNG, WebP or AVIF, at most %d MiB decoded, %d MiB across all photos in one call) "+
		"or a public http(s) url the server downloads (at most %d MiB); send a url for larger photos. Each photo may be at most %d megapixels. "+
		"Background removal is attempted unless keep_background is true, and at most one photo may set make_cover. "+
		"Photos are processed in the background, so the result lists one photo_uploads entry per photo sent, in order: "+
		"status processing with an upload_id to poll with get_photo_upload every few seconds until it is done or failed, "+
		"or status failed with an error when the photo was rejected before queueing. ",
	service.MaxItemPhotos, service.MaxItemPhotos, maxInlinePhotoBytes>>20, maxInlineTotalBytes>>20, service.MaxProductImageBytes>>20, imageprocessing.MaxUploadPixels/1_000_000,
)

type ImageFetcher interface {
	FetchImage(ctx context.Context, rawURL string) ([]byte, string, error)
}

type photoInput struct {
	ImageBase64    string `json:"image_base64,omitempty" jsonschema:"JPEG, PNG, WebP or AVIF bytes, base64-encoded, at most 4 MiB decoded; send this or url"`
	URL            string `json:"url,omitempty" jsonschema:"public http(s) image link the server downloads, at most 10 MiB; send this or image_base64"`
	KeepBackground bool   `json:"keep_background,omitempty" jsonschema:"true skips background removal for this photo"`
	MakeCover      bool   `json:"make_cover,omitempty" jsonschema:"true makes this photo the cover; at most one photo per call"`
}

type photoResult struct {
	Status   string `json:"status" jsonschema:"processing, or failed with error set"`
	UploadID string `json:"upload_id,omitempty" jsonschema:"poll get_photo_upload with this id"`
	Error    string `json:"error,omitempty"`
}

type itemWithPhotos struct {
	item
	PhotoUploads []photoResult `json:"photo_uploads,omitempty" jsonschema:"one entry per photo sent, in order"`
}

type photoUpload struct {
	ID             string `json:"id"`
	ItemID         string `json:"item_id,omitempty"`
	Status         string `json:"status" jsonschema:"processing, done or failed"`
	Error          string `json:"error,omitempty"`
	PhotoURL       string `json:"photo_url,omitempty" jsonschema:"the stored photo once done"`
	Cover          bool   `json:"cover,omitempty" jsonschema:"true when the photo became the item's cover"`
	BackgroundKept bool   `json:"background_kept,omitempty" jsonschema:"true when the photo was stored with its background, because keep_background was set or removal failed"`
}

type pendingPhoto struct {
	data           []byte
	url            string
	filename       string
	keepBackground bool
	makeCover      bool
}

func (t *tools) registerPhotoUploads(srv *mcp.Server, readOnly *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_photo_upload", Annotations: readOnly,
		Description: "Get a photo upload queued by create_item or update_item: status processing, done or failed, why it failed, " +
			"the stored photo URL, whether it became the cover and whether its background was kept. Poll every few seconds until done or failed.",
	}, t.getPhotoUpload)
}

func (t *tools) registerPhotoEdits(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_item_cover", Annotations: write("Set item cover photo", false),
		Description: "Make one of an item's photos its cover. Take photo_id from get_item's photos (the cover has no id). " +
			"The photo swaps places with the old cover, which keeps photo_id, so sending the same photo_id again swaps them back. " +
			"Returns the updated item. Requires write access.",
	}, t.setItemCover)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_item_photo",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete item photo", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Permanently delete one of an item's photos. This can't be undone. Take photo_id from get_item's photos. " +
			"The cover has no id and can't be deleted: make another photo the cover with set_item_cover first, then delete the old cover by that photo_id. " +
			"Returns the updated item. Requires write access.",
	}, t.deleteItemPhoto)
}

type itemPhotoInput struct {
	ItemID  string `json:"item_id" jsonschema:"UUID of the item"`
	PhotoID string `json:"photo_id" jsonschema:"UUID of the photo from get_item's photos"`
}

func (in itemPhotoInput) ids() (uuid.UUID, uuid.UUID, error) {
	itemID, err := parseID(in.ItemID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	photoID, err := parseID(in.PhotoID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return itemID, photoID, nil
}

func (t *tools) setItemCover(ctx context.Context, _ *mcp.CallToolRequest, in itemPhotoInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	itemID, photoID, err := in.ids()
	if err != nil {
		return nil, item{}, err
	}
	if err := t.items.SetItemPhotoAsCover(ctx, itemID, photoID); err != nil {
		return nil, item{}, t.toolError(ctx, "set_item_cover", photoNotFound(err, photoID))
	}
	return t.itemDetail(ctx, "set_item_cover", itemID)
}

func (t *tools) deleteItemPhoto(ctx context.Context, _ *mcp.CallToolRequest, in itemPhotoInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	itemID, photoID, err := in.ids()
	if err != nil {
		return nil, item{}, err
	}
	if err := t.items.DeleteItemPhoto(ctx, itemID, photoID); err != nil {
		return nil, item{}, t.toolError(ctx, "delete_item_photo", photoNotFound(err, photoID))
	}
	return t.itemDetail(ctx, "delete_item_photo", itemID)
}

func photoNotFound(err error, photoID uuid.UUID) error {
	if errors.Is(err, service.ErrItemNotFound) {
		return fmt.Errorf("failed to find photo %s on that item: %w", photoID, service.ErrNotFound)
	}
	return err
}

func (t *tools) getPhotoUpload(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, photoUpload, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return nil, photoUpload{}, err
	}
	user := identity.MustGetFromContext(ctx)
	upload, err := t.items.GetItemUpload(ctx, user.UserID, id)
	if err != nil {
		return nil, photoUpload{}, t.toolError(ctx, "get_photo_upload", err)
	}
	if upload.Kind != service.ItemPhotoJobKind || upload.Photo == nil {
		return nil, photoUpload{}, t.toolError(ctx, "get_photo_upload", fmt.Errorf("failed to find photo upload %s: %w", id, service.ErrNotFound))
	}
	return nil, toPhotoUpload(upload), nil
}

func toPhotoUpload(u service.ItemUpload) photoUpload {
	out := photoUpload{ID: u.ID.String(), ItemID: u.Photo.ItemID.String(), Error: u.ErrorMessage}
	switch {
	case u.Status == service.ItemUploadStatusCompleted:
		out.Status = photoDone
		out.PhotoURL, out.Cover = u.Photo.PhotoURL, u.Photo.Cover
		out.BackgroundKept = u.Photo.KeepBackground || u.Photo.BackgroundKept
	case u.Status.Active() && !u.NeedsOperator:
		out.Status = photoProcessing
	default:
		out.Status = photoFailed
		if out.Error == "" {
			out.Error = errPhotoStalled.Error()
		}
	}
	return out
}

func parsePhotos(in []photoInput) ([]pendingPhoto, error) {
	if len(in) > service.MaxItemPhotos {
		return nil, errTooManyPhotos
	}
	out := make([]pendingPhoto, len(in))
	covers, inline := 0, 0
	for i, p := range in {
		raw, link := strings.TrimSpace(p.ImageBase64), strings.TrimSpace(p.URL)
		if (raw == "") == (link == "") {
			return nil, fmt.Errorf("photos[%d]: %w", i, errPhotoSource)
		}
		out[i] = pendingPhoto{url: link, filename: fmt.Sprintf("mcp-photo-%d", i+1), keepBackground: p.KeepBackground, makeCover: p.MakeCover}
		if p.MakeCover {
			covers++
		}
		if link != "" {
			u, err := url.Parse(link)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fmt.Errorf("%w: photos[%d].url must be an http or https link", errInvalidInput, i)
			}
			if name := path.Base(u.Path); name != "." && name != "/" {
				out[i].filename = name
			}
			continue
		}
		data, err := decodePhoto(raw)
		if err != nil {
			return nil, fmt.Errorf("photos[%d]: %w", i, err)
		}
		inline += len(data)
		if inline > maxInlineTotalBytes {
			return nil, errPhotosTooLarge
		}
		out[i].data = data
	}
	if covers > 1 {
		return nil, fmt.Errorf("%w: only one photo can set make_cover", errInvalidInput)
	}
	return out, nil
}

func decodePhoto(raw string) ([]byte, error) {
	raw = base64Payload(raw)
	if base64.StdEncoding.DecodedLen(len(raw)) > maxInlinePhotoBytes+3 {
		return nil, errPhotoTooLarge
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, errPhotoBase64
	}
	if len(data) > maxInlinePhotoBytes {
		return nil, errPhotoTooLarge
	}
	if imageprocessing.IsAVIF(data) {
		converted, err := imageprocessing.NormalizeUpload(data)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errPhotoUnreadable, err)
		}
		return converted, nil
	}
	return data, validatePhoto(data)
}

func validatePhoto(data []byte) error {
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/webp":
		return nil
	default:
		return errUnsupportedImage
	}
}

func (t *tools) addPhotos(ctx context.Context, itemID uuid.UUID, photos []pendingPhoto) []photoResult {
	if len(photos) == 0 {
		return nil
	}
	userID := identity.MustGetFromContext(ctx).UserID
	out := make([]photoResult, len(photos))
	for i, p := range photos {
		upload, err := t.addPhoto(ctx, service.AddItemPhotoInput{
			UserID: userID, ItemID: itemID, Filename: p.filename, ImageData: p.data, KeepBackground: p.keepBackground, MakeCover: p.makeCover,
		}, p.url)
		switch {
		case err != nil:
			out[i] = photoResult{Status: photoFailed, Error: t.photoError(ctx, err)}
		case upload.Status == service.ItemUploadStatusFailed:
			out[i] = photoResult{Status: photoFailed, UploadID: upload.ID.String(), Error: upload.ErrorMessage}
		default:
			out[i] = photoResult{Status: photoProcessing, UploadID: upload.ID.String()}
		}
	}
	return out
}

func (t *tools) addPhoto(ctx context.Context, in service.AddItemPhotoInput, link string) (service.ItemUpload, error) {
	if link != "" {
		if t.images == nil {
			return service.ItemUpload{}, errPhotoFetchFailed
		}
		data, _, err := t.images.FetchImage(ctx, link)
		if err != nil {
			return service.ItemUpload{}, fmt.Errorf("%w: %w", errPhotoFetchFailed, err)
		}
		if err := validatePhoto(data); err != nil {
			return service.ItemUpload{}, err
		}
		in.ImageData = data
	}
	return t.items.AddItemPhoto(ctx, in)
}

func (t *tools) photoError(ctx context.Context, err error) string {
	switch {
	case errors.Is(err, service.ErrProductImageTooLarge):
		return errPhotoURLTooLarge.Error()
	case errors.Is(err, errPhotoFetchFailed):
		t.logger.WarnContext(ctx, "mcp photo fetch failed", slog.Any("error", err))
		return fetchReason(err)
	case errors.Is(err, errUnsupportedImage):
		return err.Error()
	case errors.Is(err, imageprocessing.ErrTooManyPixels):
		return errPhotoPixels.Error()
	case errors.Is(err, imageprocessing.ErrUnreadable):
		t.logger.WarnContext(ctx, "mcp photo unreadable", slog.Any("error", err))
		return errPhotoUnreadable.Error()
	case errors.Is(err, service.ErrItemPhotoLimit):
		return fmt.Sprintf("%s: an item holds at most %d photos besides its cover, counting photos still processing", service.ErrItemPhotoLimit, service.MaxItemPhotos)
	case errors.Is(err, service.ErrItemNotFound):
		return service.ErrItemNotFound.Error()
	case errors.Is(err, service.ErrJobDispatchCommitUnknown):
		t.logger.WarnContext(ctx, "mcp photo dispatch unknown", slog.Any("error", err))
		return errPhotoMaybeQueued.Error()
	default:
		t.logger.ErrorContext(ctx, "mcp photo upload failed", slog.Any("error", err))
		return "failed to queue photo"
	}
}

func fetchReason(err error) string {
	var status service.HTTPStatusError
	switch {
	case errors.Is(err, service.ErrInvalidProductURL):
		return "failed to fetch photo: url must be an http or https link"
	case errors.As(err, &status):
		return fmt.Sprintf("failed to fetch photo: url returned HTTP %d", int(status))
	case errors.Is(err, service.ErrProductPageTimeout):
		return "failed to fetch photo: url timed out"
	default:
		return errPhotoFetchFailed.Error()
	}
}
