package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/auth"
)

// TODO: turn this into an enum, maybe in sep file
const ItemAnalyzeUploadJobKind = "item.analyze_upload"

type EnqueueAnalyzeUploadInput struct {
	UserID            uuid.UUID
	JobID             uuid.UUID
	SourceImageKey    string
	SourceContentType string
	SourceFilename    string
}

type ItemJobDispatcher interface {
	EnqueueAnalyzeUpload(ctx context.Context, input EnqueueAnalyzeUploadInput) (int64, error)
}

type ProcessAnalyzeUploadResult struct {
	Item     Item
	Analysis ai.AnalyzeResult
}

func (s *ItemService) ProcessAnalyzeUpload(ctx context.Context, payload AnalyzeUploadPayload) (_ ProcessAnalyzeUploadResult, retErr error) {
	if _, err := s.uploads.MarkJobProcessing(ctx, payload.JobID); err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to mark job %s as processing: %w", payload.JobID.String(), err)
	}

	defer func() {
		if retErr == nil {
			return
		}

		if _, err := s.uploads.MarkJobFailed(ctx, db.MarkJobFailedParams{
			ID:           payload.JobID,
			ErrorMessage: pgtype.Text{String: retErr.Error(), Valid: true},
		}); err != nil {
			retErr = fmt.Errorf("failed to mark job %s as failed after processing error: %w", payload.JobID.String(), err)
		}
	}()

	user := auth.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get authenticated job user from context")
	}

	userID := user.UserID

	sourceBytes, _, err := s.photos.GetImage(ctx, payload.SourceImageKey)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get source image %q: %w", payload.SourceImageKey, err)
	}

	orientedBytes, err := imageprocessing.ProcessImage(sourceBytes)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to process image: %w", err)
	}

	base64Img := base64.StdEncoding.EncodeToString(orientedBytes)
	s.logger.DebugContext(ctx, "ai analyzing queued image", "image_size_kb", len(orientedBytes)/1024, "source_image_key", payload.SourceImageKey)

	analysis, err := s.analyzer.AnalyzeImage(ctx, base64Img)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to analyze image: %w", err)
	}

	finalImageKey, err := s.uploadFinalAnalyzedImage(ctx, userID, orientedBytes)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, err
	}

	item, err := s.CreateItem(ctx, userID, CreateItemInput{
		Name:        firstNonEmpty(analysis.Name, "Untitled"),
		Description: analysis.Description,
		Category:    firstNonEmpty(analysis.Category, "Tops"),
		Brand:       analysis.Brand,
		Color:       analysis.Color,
		ImageURL:    fmt.Sprintf("/images/%s", finalImageKey),
	})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, finalImageKey)
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to create analyzed item: %w", err)
	}

	resultJSON, err := json.Marshal(map[string]any{"created_item_id": item.ID.String()})
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to marshal job result: %w", err)
	}
	if _, err := s.uploads.MarkJobCompleted(ctx, db.MarkJobCompletedParams{
		ID:           payload.JobID,
		Result:       resultJSON,
		ResourceType: pgtype.Text{String: "item", Valid: true},
		ResourceID:   uuid.NullUUID{UUID: item.ID, Valid: true},
	}); err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to mark job %s as completed: %w", payload.JobID.String(), err)
	}

	if err := s.photos.DeleteImage(ctx, payload.SourceImageKey); err != nil {
		s.logger.WarnContext(ctx, "failed to delete source image after analysis", "source_image_key", payload.SourceImageKey, "error", err)
	}

	return ProcessAnalyzeUploadResult{Item: item, Analysis: analysis}, nil
}

func (s *ItemService) uploadFinalAnalyzedImage(ctx context.Context, userID uuid.UUID, orientedBytes []byte) (string, error) {
	cleanBytes, err := s.rembg.RemoveBackground(ctx, orientedBytes)
	if err == nil {
		cleanKey := fmt.Sprintf("items/%s/%s.png", userID.String(), uuid.Must(uuid.NewV7()).String())
		if err := s.photos.UploadImage(ctx, userID, cleanBytes, cleanKey, "image/png"); err != nil {
			return "", fmt.Errorf("failed to upload cleaned image: %w", err)
		}

		return cleanKey, nil
	}

	contentType := http.DetectContentType(orientedBytes[:min(512, len(orientedBytes))])
	finalKey := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), extensionFromContentType(contentType))
	if err := s.photos.UploadImage(ctx, userID, orientedBytes, finalKey, contentType); err != nil {
		return "", fmt.Errorf("failed to upload processed image: %w", err)
	}

	return finalKey, nil
}
