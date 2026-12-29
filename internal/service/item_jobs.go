package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

const ItemAnalyzeUploadJobKind = "item.analyze_upload"

type EnqueueAnalyzeUploadInput struct {
	Job               CreateJobInput
	SourceImageKey    string
	SourceContentType string
	SourceFilename    string
	KeepBackground    bool
	OutfitID          *uuid.UUID
	CategoryHint      string
	Replaces          uuid.UUID
	AdoptSource       bool
}

type ItemJobDispatcher interface {
	EnqueueAnalyzeUpload(ctx context.Context, input EnqueueAnalyzeUploadInput) (JobSnapshot, error)
	EnqueueItemPhoto(ctx context.Context, input EnqueueItemPhotoInput) (JobSnapshot, error)
}

type ProcessAnalyzeUploadInput struct {
	JobID             uuid.UUID
	SourceImageKey    string
	SourceContentType string
	SourceFilename    string
	KeepBackground    bool
	OutfitID          *uuid.UUID
	CategoryHint      string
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

type ItemJobCompleter interface {
	CompleteItemJob(ctx context.Context, input CompleteItemJobInput) (CompleteItemJobResult, error)
}

type CompleteItemJobInput struct {
	JobID, UserID uuid.UUID
	Kind          string
	Item          CreateItemInput
	OutfitID      *uuid.UUID
}

type CompleteItemJobResult struct {
	Item          Item
	AttachmentErr error
}

var ErrItemJobCommitUnknown = errors.New("item job commit outcome unknown")

func (s *ItemService) ProcessAnalyzeUpload(ctx context.Context, input ProcessAnalyzeUploadInput) (_ ProcessAnalyzeUploadResult, retErr error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return ProcessAnalyzeUploadResult{}, errors.New("failed to get authenticated job user from context")
	}
	userID := user.UserID
	job, err := s.uploads.GetJob(ctx, userID, input.JobID)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get upload job: %w", err)
	}
	if job.Status == JobStatusCompleted {
		return ProcessAnalyzeUploadResult{}, nil
	}
	workflow := newJobWorkflow(s.uploads)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrJobAlreadyCompleted) {
			return ProcessAnalyzeUploadResult{}, nil
		}
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to mark job %s as processing: %w", input.JobID, err)
	}

	defer func() {
		if retErr == nil {
			return
		}

		retErr = recordUploadFailure(ctx, s.uploads, recordUploadFailureInput{jobID: input.JobID, err: retErr, message: uploadFailureMessage(retErr)})
	}()

	sourceBytes, _, err := s.photos.GetImage(ctx, input.SourceImageKey)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to get source image %q: %w", input.SourceImageKey, err)
	}

	orientedBytes, err := imageprocessing.ProcessImage(sourceBytes)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to process image: %w: %w: %w", ErrJobPermanent, errUploadUnreadable, err)
	}

	base64Img := base64.StdEncoding.EncodeToString(orientedBytes)
	s.logger.DebugContext(ctx, "ai analyzing queued image", "image_size_kb", len(orientedBytes)/1024, "source_image_key", input.SourceImageKey)

	analysis, err := s.analyzer.AnalyzeImage(ctx, base64Img)
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to analyze image: %w: %w", errUploadAnalysis, err)
	}

	final, err := s.uploadFinalAnalyzedImage(ctx, finalImageInput{
		userID: userID, jobID: input.JobID, image: orientedBytes, keepBackground: input.KeepBackground,
	})
	if err != nil {
		return ProcessAnalyzeUploadResult{}, err
	}

	result, err := s.transactions.CompleteItemJob(ctx, CompleteItemJobInput{
		JobID: input.JobID, UserID: userID, Kind: ItemAnalyzeUploadJobKind, OutfitID: input.OutfitID,
		Item: CreateItemInput{
			Name:             firstNonEmpty(analysis.Name, "Untitled"),
			Description:      analysis.Description,
			Category:         firstNonEmpty(analysis.Category, input.CategoryHint, "Tops"),
			Brand:            analysis.Brand,
			Color:            analysis.Color,
			ColorSwatch:      firstNonEmpty(swatchOrMatch(analysis.ColorSwatch, analysis.Color), final.swatch),
			Formality:        analysis.Formality,
			Pattern:          analysis.Pattern,
			ImageURL:         imageProxyURL(final.key),
			ImageLuminance:   final.luminance,
			ImageMeasured:    true,
			Materials:        SanitizeMaterials(materialsFromAI(analysis.Materials)),
			CareInstructions: analysis.CareInstructions,
		},
	})
	if (err != nil || result.Item.ID == uuid.Nil) && !errors.Is(err, ErrItemJobCommitUnknown) {
		if releaseErr := releaseUploadCandidate(ctx, s.objects, final.key); releaseErr != nil {
			s.logger.WarnContext(ctx, "failed to release analyzed image", "job_id", input.JobID, "error", releaseErr)
		}
	}
	if err != nil {
		return ProcessAnalyzeUploadResult{}, fmt.Errorf("failed to create analyzed item: %w", err)
	}
	if result.Item.ID == uuid.Nil {
		return ProcessAnalyzeUploadResult{}, nil
	}
	if result.AttachmentErr != nil {
		s.logger.WarnContext(ctx, "failed to add uploaded item to outfit", "outfit_id", input.OutfitID, "item_id", result.Item.ID, "error", result.AttachmentErr)
	}
	s.queueEmbed(ctx, result.Item.ID)

	return ProcessAnalyzeUploadResult{Item: result.Item, Analysis: analysis}, nil
}

type finalImageInput struct {
	userID, jobID  uuid.UUID
	photoItemID    uuid.UUID
	image          []byte
	keepBackground bool
	itemEdit       bool
	requireCutout  bool
}

func (in finalImageInput) key(ext string) string {
	if in.photoItemID != uuid.Nil {
		return ItemPhotoKey(in.userID, in.photoItemID, ext)
	}
	return ItemImageKey(in.userID, ext)
}

type finalImage struct {
	key            string
	backgroundKept bool
	luminance      *float32
	swatch         string
}

func (s *ItemService) measureLuminance(ctx context.Context, cutout []byte) *float32 {
	luminance, ok, err := imageprocessing.MeasureLuminance(cutout)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to measure photo luminance", "error", err)
	}
	if !ok {
		return nil
	}
	return new(float32(luminance))
}

func (s *ItemService) uploadFinalAnalyzedImage(ctx context.Context, in finalImageInput) (finalImage, error) {
	if !in.keepBackground {
		cleanBytes, err := s.rembg.RemoveBackground(ctx, in.image)
		if err == nil {
			luminance := s.measureLuminance(ctx, cleanBytes)
			if in.requireCutout && luminance == nil {
				return finalImage{}, fmt.Errorf("failed to remove background: no cut-out returned: %w", ErrJobPermanent)
			}
			key := in.key(".png")
			if err := s.putUploadCandidate(ctx, candidateImage{userID: in.userID, jobID: in.jobID, key: key, data: cleanBytes, contentType: "image/png", itemEdit: in.itemEdit}); err != nil {
				return finalImage{}, fmt.Errorf("failed to upload cleaned image: %w", err)
			}
			swatch, err := imageprocessing.MeasureSwatch(cleanBytes)
			if err != nil {
				s.logger.WarnContext(ctx, "failed to measure cover photo colour", "error", err)
			}
			return finalImage{key: key, luminance: luminance, swatch: swatch}, nil
		}
		if in.requireCutout {
			return finalImage{}, fmt.Errorf("failed to remove existing photo background: %w", err)
		}
	}

	media := imageprocessing.DetectMedia(in.image)
	key := in.key(media.Extension)
	if err := s.putUploadCandidate(ctx, candidateImage{userID: in.userID, jobID: in.jobID, key: key, data: in.image, contentType: media.ContentType, itemEdit: in.itemEdit}); err != nil {
		return finalImage{}, fmt.Errorf("failed to upload processed image: %w", err)
	}
	return finalImage{key: key, backgroundKept: true}, nil
}

type candidateImage struct {
	userID      uuid.UUID
	jobID       uuid.UUID
	key         string
	data        []byte
	contentType string
	itemEdit    bool
}

func (s *ItemService) putUploadCandidate(ctx context.Context, in candidateImage) error {
	if in.itemEdit {
		// The write deadline must be shorter than the orphan grace period.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := s.transactions.RecordReplacementImage(ctx, in.key); err != nil {
			return err
		}
	} else if in.jobID != uuid.Nil {
		if err := s.objects.RecordUploadCandidate(ctx, in.jobID, in.key); err != nil {
			return err
		}
	}
	return s.photos.UploadImage(ctx, in.userID, in.data, in.key, in.contentType)
}
