package service

import (
	"errors"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

const ItemAnalyzeUploadJobKind = "item.analyze_upload"

type EnqueueAnalyzeUploadInput struct {
	UserID            uuid.UUID
	JobID             uuid.UUID
	SourceImageKey    string
	SourceContentType string
	SourceFilename    string
	KeepBackground    bool
	OutfitID          *uuid.UUID
}

type ItemJobDispatcher interface {
	EnqueueAnalyzeUpload(ctx context.Context, input EnqueueAnalyzeUploadInput) (int64, error)
}

type ProcessAnalyzeUploadInput struct {
	JobID             uuid.UUID
	SourceImageKey    string
	SourceContentType string
	SourceFilename    string
	KeepBackground    bool
	OutfitID          *uuid.UUID
}

type ProcessAnalyzeUploadResult struct {
	Item     Item
	Analysis ai.AnalyzeResult
}

var (
	errUploadUnreadable = errors.New("upload image unreadable")
	errUploadAnalysis   = errors.New("upload analysis failed")
)

const (
	uploadFailedUnreadable = "Couldn't read that photo. Try a JPG, PNG or WebP."
	uploadFailedAnalysis   = "AI couldn't tag this photo. Try again, or use Quick Add."
	uploadFailedGeneric    = "Couldn't add this photo. Try again in a moment."
	uploadFailedStore      = "Couldn't save this photo. Try again in a moment."
	uploadFailedQueue      = "Couldn't start tagging this photo. Try again in a moment."
)

func uploadFailureMessage(err error) string {
	switch {
	case errors.Is(err, errUploadUnreadable):
		return uploadFailedUnreadable
	case errors.Is(err, errUploadAnalysis):
		return uploadFailedAnalysis
	default:
		return uploadFailedGeneric
	}
}

func (s *ItemService) ProcessAnalyzeUpload(ctx context.Context, input ProcessAnalyzeUploadInput) (_ ProcessAnalyzeUploadResult, retErr error) {
	workflow := newJobWorkflow(s.uploads)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to mark job %s as processing: %w", input.JobID.String(), err)
	}

	defer func() {
		if retErr == nil {
			return
		}

		if _, err := workflow.markFailed(ctx, input.JobID, uploadFailureMessage(retErr)); err != nil {
			retErr = fmt.Errorf("failed to mark job %s as failed after processing error: %w", input.JobID.String(), err)
		}
	}()

	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get authenticated job user from context")
	}

	userID := user.UserID

	sourceBytes, _, err := s.photos.GetImage(ctx, input.SourceImageKey)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get source image %q: %w", input.SourceImageKey, err)
	}

	orientedBytes, err := imageprocessing.ProcessImage(sourceBytes)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to process image: %w: %w", errUploadUnreadable, err)
	}

	base64Img := base64.StdEncoding.EncodeToString(orientedBytes)
	s.logger.DebugContext(ctx, "ai analyzing queued image", "image_size_kb", len(orientedBytes)/1024, "source_image_key", input.SourceImageKey)

	analysis, err := s.analyzer.AnalyzeImage(ctx, base64Img)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to analyze image: %w: %w", errUploadAnalysis, err)
	}

	finalImageKey, err := s.uploadFinalAnalyzedImage(ctx, userID, orientedBytes, input.KeepBackground)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, err
	}

	item, err := s.CreateItem(ctx, userID, CreateItemInput{
		Name:        firstNonEmpty(analysis.Name, "Untitled"),
		Description: analysis.Description,
		Category:    firstNonEmpty(analysis.Category, "Tops"),
		Brand:       analysis.Brand,
		Color:       analysis.Color,
		ImageURL:    imageProxyURL(finalImageKey),
	})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, finalImageKey)
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to create analyzed item: %w", err)
	}

	if input.OutfitID != nil && s.outfits != nil {
		if err := s.outfits.AddItemToOutfit(ctx, *input.OutfitID, item.ID); err != nil {
			s.logger.WarnContext(ctx, "failed to add uploaded item to outfit", "outfit_id", input.OutfitID, "item_id", item.ID, "error", err)
		}
	}

	resultJSON, err := json.Marshal(map[string]any{"created_item_id": item.ID.String()})
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to marshal job result: %w", err)
	}
	if err := workflow.markCompleted(ctx, input.JobID, resultJSON, "item", item.ID); err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to mark job %s as completed: %w", input.JobID.String(), err)
	}

	if err := s.photos.DeleteImage(ctx, input.SourceImageKey); err != nil {
		s.logger.WarnContext(ctx, "failed to delete source image after analysis", "source_image_key", input.SourceImageKey, "error", err)
	}

	return ProcessAnalyzeUploadResult{Item: item, Analysis: analysis}, nil
}

func (s *ItemService) uploadFinalAnalyzedImage(ctx context.Context, userID uuid.UUID, orientedBytes []byte, keepBackground bool) (string, error) {
	if !keepBackground {
		if key, ok, err := s.uploadBackgroundRemoved(ctx, userID, orientedBytes); ok || err != nil {
			return key, err
		}
	}

	media := imageprocessing.DetectMedia(orientedBytes)
	finalKey := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)
	if err := s.photos.UploadImage(ctx, userID, orientedBytes, finalKey, media.ContentType); err != nil {
		return "", fmt.Errorf("failed to upload processed image: %w", err)
	}

	return finalKey, nil
}

func (s *ItemService) uploadBackgroundRemoved(ctx context.Context, userID uuid.UUID, orientedBytes []byte) (string, bool, error) {
	cleanBytes, err := s.rembg.RemoveBackground(ctx, orientedBytes)
	if err != nil {
		return "", false, nil
	}

	cleanKey := fmt.Sprintf("items/%s/%s.png", userID.String(), uuid.Must(uuid.NewV7()).String())
	if err := s.photos.UploadImage(ctx, userID, cleanBytes, cleanKey, "image/png"); err != nil {
		return "", false, fmt.Errorf("failed to upload cleaned image: %w", err)
	}

	return cleanKey, true, nil
}
