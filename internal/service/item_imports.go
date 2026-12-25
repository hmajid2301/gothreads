package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
)

const (
	ItemImportLinkJobKind = "item.import_link"
	MaxImportLinks        = 10
)

type ImportStage string

const (
	ImportStageQueued      ImportStage = "queued"
	ImportStageFetching    ImportStage = "fetching"
	ImportStageReading     ImportStage = "reading"
	ImportStageSavingPhoto ImportStage = "saving_photo"
	ImportStageDone        ImportStage = "done"
)

type ImportFailReason string

const (
	ImportFailBlocked   ImportFailReason = "blocked"
	ImportFailNotFound  ImportFailReason = "not_found"
	ImportFailTimeout   ImportFailReason = "timeout"
	ImportFailNoDetails ImportFailReason = "no_details"
)

const (
	importFailedFetch       = "Couldn't read that page"
	importFailedBlocked     = "This shop blocks automatic reading. Paste the page source instead."
	importFailedNotFound    = "Page not found. Check the link is right."
	importFailedTimeout     = "The shop took too long to respond"
	importFailedParse       = "Couldn't read that page source"
	importFailedNoDetails   = "No product details found on that page"
	importFailedNoDetailsIn = "No product details found in that page source"
	importFailedSave        = "Couldn't save that item"
	importFailedQueue       = "Couldn't start that import"
)

var (
	ErrNoLinks            = errors.New("no links to import")
	ErrTooManyLinks       = errors.New("too many links to import")
	ErrImportNotRetryable = errors.New("import cannot be retried")
)

type ImportFailedError struct {
	Message   string
	Reason    ImportFailReason
	Permanent bool
	Err       error
}

func (e *ImportFailedError) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return fmt.Sprintf("%s: %v", e.Message, e.Err)
}

func (e *ImportFailedError) Unwrap() []error {
	var errs []error
	if e.Err != nil {
		errs = append(errs, e.Err)
	}
	switch {
	case e.Reason == ImportFailBlocked:
		errs = append(errs, ErrJobNeedsHelp)
	case e.Permanent || e.Reason == ImportFailNotFound || e.Reason == ImportFailNoDetails:
		errs = append(errs, ErrJobPermanent)
	}
	return errs
}

type EnqueueImportLinkInput struct {
	Job       CreateJobInput
	Replaces  uuid.UUID
	SourceURL string
	PageHTML  string
	OutfitID  *uuid.UUID
}

type ImportJobDispatcher interface {
	EnqueueImportLink(ctx context.Context, input EnqueueImportLinkInput) (JobSnapshot, error)
}

type OutfitItemAppender interface {
	OutfitExists(ctx context.Context, outfitID uuid.UUID) (bool, error)
	AddItemToOutfit(ctx context.Context, outfitID, itemID uuid.UUID) error
}

func ImportLinkDedupKey(jobID uuid.UUID, sourceURL string) string {
	return fmt.Sprintf("%s:%s", jobID, sourceURL)
}

type QueueImportsInput struct {
	Links        []string
	OutfitID     *uuid.UUID
	CategoryHint string
}

type RetryImportInput struct {
	JobID    uuid.UUID
	PageHTML string
}

type ProcessImportInput struct {
	JobID     uuid.UUID
	SourceURL string
	PageHTML  string
	OutfitID  *uuid.UUID
}

func (s *ProductImportService) QueueImports(ctx context.Context, userID uuid.UUID, input QueueImportsInput) ([]ItemUpload, error) {
	links := uniqueImportLinks(input.Links)
	switch {
	case len(links) == 0:
		return nil, ErrNoLinks
	case len(links) > MaxImportLinks:
		return nil, ErrTooManyLinks
	}
	if input.OutfitID != nil {
		if s.outfits == nil {
			return nil, ErrOutfitNotFound
		}
		exists, err := s.outfits.OutfitExists(ctx, *input.OutfitID)
		if err != nil {
			return nil, fmt.Errorf("failed to check import outfit %s: %w", input.OutfitID, err)
		}
		if !exists {
			return nil, ErrOutfitNotFound
		}
	}

	batchID := uuid.Must(uuid.NewV7()).String()
	uploads := make([]ItemUpload, 0, len(links))
	for _, link := range links {
		upload, err := s.queueImport(ctx, queueImportInput{
			UserID: userID,
			State:  jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: link, OutfitID: outfitIDString(input.OutfitID), CategoryHint: input.CategoryHint},
		})
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, upload)
	}
	return uploads, nil
}

func (s *ProductImportService) RetryImport(ctx context.Context, userID uuid.UUID, input RetryImportInput) (ItemUpload, error) {
	job, err := s.jobs.GetJob(ctx, userID, input.JobID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to get import job %s: %w", input.JobID, err)
	}
	if job.Kind != ItemImportLinkJobKind {
		return ItemUpload{}, fmt.Errorf("failed to find import job %s: %w", input.JobID, ErrNotFound)
	}
	state, err := jobpayloads.UnmarshalImportLinkState(job.Payload)
	if err != nil {
		return ItemUpload{}, err
	}
	if job.NeedsOperator || (job.Status != JobStatusFailed && job.Status != JobStatusNeedsHelp) || state.RetriedAs != "" {
		return ItemUpload{}, ErrImportNotRetryable
	}

	return s.queueImport(ctx, queueImportInput{
		UserID: userID,
		State: jobpayloads.ImportLinkState{
			BatchID: state.BatchID, SourceURL: state.SourceURL, OutfitID: state.OutfitID, CategoryHint: state.CategoryHint,
			CreatedItemID: state.CreatedItemID, PhotoMissing: state.PhotoMissing,
		},
		PageHTML: input.PageHTML,
		Replaces: job.ID,
	})
}

type queueImportInput struct {
	UserID   uuid.UUID
	State    jobpayloads.ImportLinkState
	PageHTML string
	Replaces uuid.UUID
}

func (s *ProductImportService) queueImport(ctx context.Context, input queueImportInput) (ItemUpload, error) {
	state := input.State
	state.Stage = string(ImportStageQueued)
	state.Pasted = input.PageHTML != ""
	payload, err := jobpayloads.MarshalImportLinkState(state)
	if err != nil {
		return ItemUpload{}, err
	}

	outfitID, err := parseOptionalUUID(state.OutfitID)
	if err != nil {
		return ItemUpload{}, err
	}
	job := CreateJobInput{UserID: input.UserID, Kind: ItemImportLinkJobKind, Label: state.SourceURL, Payload: payload}
	queued, err := s.dispatcher.EnqueueImportLink(ctx, EnqueueImportLinkInput{
		Job: job, Replaces: input.Replaces, SourceURL: state.SourceURL, PageHTML: input.PageHTML, OutfitID: outfitID,
	})
	if err != nil {
		if input.Replaces != uuid.Nil || errors.Is(err, ErrJobDispatchCommitUnknown) {
			return ItemUpload{}, err
		}
		s.logger.ErrorContext(ctx, "failed to enqueue import link job", "source_url", state.SourceURL, "error", err)
		return failedUpload(ctx, s.jobs, failedUploadInput{job: job, message: importFailedQueue})
	}
	return itemUploadFromSnapshot(queued), nil
}

func (s *ProductImportService) ProcessImport(ctx context.Context, input ProcessImportInput) (_ Item, retErr error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return Item{}, fmt.Errorf("failed to get authenticated job user from context")
	}
	userID := user.UserID

	job, err := s.jobs.GetJob(ctx, userID, input.JobID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to get import job %s: %w", input.JobID, err)
	}
	state, err := jobpayloads.UnmarshalImportLinkState(job.Payload)
	if err != nil {
		return Item{}, err
	}
	// A retried job is superseded by its replacement; finishing it too would duplicate the item.
	if job.Status == JobStatusCompleted || state.RetriedAs != "" {
		s.logger.InfoContext(ctx, "skipping superseded import job", "job_id", input.JobID, "status", job.Status)
		return Item{}, nil
	}

	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrJobAlreadyCompleted) {
			return Item{}, nil
		}
		return Item{}, fmt.Errorf("failed to mark job %s as processing: %w", input.JobID, err)
	}

	defer func() {
		if retErr == nil {
			return
		}
		message := importFailedSave
		var importErr *ImportFailedError
		if errors.As(retErr, &importErr) {
			message = importErr.Message
			if importErr.Reason != "" {
				if err := s.saveImportProgress(ctx, importProgress{jobID: input.JobID, FailReason: importErr.Reason}); err != nil {
					s.logger.WarnContext(ctx, "failed to record import failure reason", "job_id", input.JobID, "error", err)
				}
			}
		}
		retErr = recordUploadFailure(ctx, s.jobs, recordUploadFailureInput{jobID: input.JobID, err: retErr, message: message})
	}()

	completion := CompleteItemJobInput{JobID: input.JobID, UserID: userID, Kind: ItemImportLinkJobKind, OutfitID: input.OutfitID}
	if state.CreatedItemID != "" {
		return s.completeImport(ctx, completion)
	}

	pasted := input.PageHTML != ""
	if err := s.saveImportProgress(ctx, importProgress{jobID: input.JobID, Stage: ImportStageFetching}); err != nil {
		return Item{}, err
	}
	page, err := s.fetchImportPage(ctx, input)
	if err != nil {
		if pasted {
			return Item{}, &ImportFailedError{Message: importFailedParse, Permanent: true, Err: err}
		}
		return Item{}, fetchFailure(err)
	}

	if err := s.saveImportProgress(ctx, importProgress{jobID: input.JobID, Stage: ImportStageReading}); err != nil {
		return Item{}, err
	}
	details := s.preview(ctx, page).Details
	if importDetailsEmpty(details) {
		if pasted {
			return Item{}, &ImportFailedError{Message: importFailedNoDetailsIn, Reason: ImportFailNoDetails}
		}
		return Item{}, &ImportFailedError{Message: importFailedNoDetails, Reason: ImportFailNoDetails}
	}

	if err := s.saveImportProgress(ctx, importProgress{jobID: input.JobID, Stage: ImportStageSavingPhoto}); err != nil {
		return Item{}, err
	}
	imageURL := ""
	if len(details.ImageURLs) > 0 {
		imageURL, err = s.storeImage(ctx, storeImageInput{
			userID: userID, jobID: input.JobID, link: CreateItemFromLinkInput{ImageURL: details.ImageURLs[0]},
		})
		if err != nil {
			s.logger.WarnContext(ctx, "failed to save imported product photo", "job_id", input.JobID, "error", err)
			imageURL = ""
		}
	}

	completion.Item = CreateItemInput{
		Name:             firstNonEmpty(details.Title, "Untitled"),
		Description:      details.Description,
		Category:         firstNonEmpty(details.Category, state.CategoryHint),
		Brand:            details.Brand,
		Color:            details.Color,
		ImageURL:         imageURL,
		Price:            details.Price,
		SourceURL:        input.SourceURL,
		Materials:        SanitizeMaterials(details.Materials),
		WashingDetails:   details.WashingDetails,
		CareInstructions: details.CareInstructions,
		Formality:        details.Formality,
		Pattern:          details.Pattern,
		IsDraft:          true,
	}
	if size, ok := s.usualSize(ctx, completion.Item.Category, details.Brand); ok {
		completion.Item.Size = ItemSize{Main: &size}
	}
	return s.completeImport(ctx, completion)
}

func (s *ProductImportService) completeImport(ctx context.Context, input CompleteItemJobInput) (Item, error) {
	result, err := s.transactions.CompleteItemJob(ctx, input)
	if key, ok := strings.CutPrefix(input.Item.ImageURL, imageProxyURL("")); ok && key != "" &&
		(err != nil || result.Item.ID == uuid.Nil || result.Item.ImageURL != input.Item.ImageURL) && !errors.Is(err, ErrItemJobCommitUnknown) {
		if releaseErr := releaseUploadCandidate(ctx, s.objects, key); releaseErr != nil {
			s.logger.WarnContext(ctx, "failed to release imported product photo", "job_id", input.JobID, "error", releaseErr)
		}
	}
	if err != nil {
		return Item{}, fmt.Errorf("failed to create imported item: %w", err)
	}
	if result.AttachmentErr != nil {
		s.logger.WarnContext(ctx, "failed to add imported item to outfit", "outfit_id", input.OutfitID, "item_id", result.Item.ID, "error", result.AttachmentErr)
	}
	if result.Item.ID != uuid.Nil {
		queueEmbed(ctx, queueEmbedInput{embeds: s.embeds, logger: s.logger, itemID: result.Item.ID})
	}
	return result.Item, nil
}

func fetchFailure(err error) *ImportFailedError {
	switch {
	case errors.Is(err, ErrProductPageBlocked):
		return &ImportFailedError{Message: importFailedBlocked, Reason: ImportFailBlocked, Err: err}
	case errors.Is(err, ErrProductPageNotFound):
		return &ImportFailedError{Message: importFailedNotFound, Reason: ImportFailNotFound, Err: err}
	case errors.Is(err, ErrProductPageTimeout):
		return &ImportFailedError{Message: importFailedTimeout, Reason: ImportFailTimeout, Err: err}
	default:
		return &ImportFailedError{Message: importFailedFetch, Err: err}
	}
}

func (s *ProductImportService) fetchImportPage(ctx context.Context, input ProcessImportInput) (ProductPage, error) {
	if input.PageHTML != "" {
		return s.scraper.ParsePage(input.SourceURL, input.PageHTML)
	}
	return s.scraper.ScrapePage(ctx, input.SourceURL)
}

type importProgress struct {
	jobID      uuid.UUID
	Stage      ImportStage      `json:"stage,omitempty"`
	FailReason ImportFailReason `json:"fail_reason,omitempty"`
}

func (s *ProductImportService) saveImportProgress(ctx context.Context, progress importProgress) error {
	payload, err := json.Marshal(progress)
	if err != nil {
		return fmt.Errorf("failed to marshal import progress: %w", err)
	}
	if err := s.jobs.UpdateJobPayload(ctx, progress.jobID, payload); err != nil {
		return fmt.Errorf("failed to update import job %s payload: %w", progress.jobID, err)
	}
	return nil
}

func importDetailsEmpty(d ProductDetails) bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil &&
		d.Description == "" && d.Category == "" && d.Color == "" && len(d.Materials) == 0 &&
		len(d.ImageURLs) == 0
}

func uniqueImportLinks(raw []string) []string {
	seen := map[string]bool{}
	var links []string
	for _, link := range raw {
		link = strings.TrimSpace(link)
		if link == "" || seen[link] {
			continue
		}
		seen[link] = true
		links = append(links, link)
	}
	return links
}

func outfitIDString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func parseOptionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.FromString(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to parse id %q: %w", raw, err)
	}
	return &id, nil
}

func (s *ProductImportService) usualSize(ctx context.Context, category, brand string) (Size, bool) {
	if category == "" || s.mySizes == nil {
		return Size{}, false
	}
	mine, err := s.mySizes.ListMySizes(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to list my sizes for pre-fill", "error", err)
		return Size{}, false
	}
	return UsualSize(mine, UsualSizeQuery{Category: category, Brand: brand})
}
