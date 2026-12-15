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
	Message string
	Reason  ImportFailReason
	Err     error
}

func (e *ImportFailedError) Error() string {
	if e.Err == nil {
		return e.Message
	}
	return fmt.Sprintf("%s: %v", e.Message, e.Err)
}

func (e *ImportFailedError) Unwrap() error { return e.Err }

type EnqueueImportLinkInput struct {
	UserID    uuid.UUID
	JobID     uuid.UUID
	SourceURL string
	PageHTML  string
	OutfitID  *uuid.UUID
}

type ImportJobDispatcher interface {
	EnqueueImportLink(ctx context.Context, input EnqueueImportLinkInput) (int64, error)
}

type OutfitItemAppender interface {
	DraftOutfitExists(ctx context.Context, outfitID uuid.UUID) (bool, error)
	AddItemToOutfit(ctx context.Context, outfitID, itemID uuid.UUID) error
}

func ImportLinkDedupKey(jobID uuid.UUID, sourceURL string) string {
	return fmt.Sprintf("%s:%s", jobID, sourceURL)
}

type QueueImportsInput struct {
	Links    []string
	OutfitID *uuid.UUID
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
		exists, err := s.outfits.DraftOutfitExists(ctx, *input.OutfitID)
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
			State:  jobpayloads.ImportLinkState{BatchID: batchID, SourceURL: link, OutfitID: outfitIDString(input.OutfitID)},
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
	if job.Status != JobStatusFailed || state.RetriedAs != "" {
		return ItemUpload{}, ErrImportNotRetryable
	}

	return s.queueImport(ctx, queueImportInput{
		UserID:   userID,
		State:    jobpayloads.ImportLinkState{BatchID: state.BatchID, SourceURL: state.SourceURL, OutfitID: state.OutfitID},
		PageHTML: input.PageHTML,
		Replaces: &job.ID,
	})
}

type queueImportInput struct {
	UserID   uuid.UUID
	State    jobpayloads.ImportLinkState
	PageHTML string
	Replaces *uuid.UUID
}

func (s *ProductImportService) queueImport(ctx context.Context, input queueImportInput) (ItemUpload, error) {
	state := input.State
	state.Stage = string(ImportStageQueued)
	state.Pasted = input.PageHTML != ""
	payload, err := jobpayloads.MarshalImportLinkState(state)
	if err != nil {
		return ItemUpload{}, err
	}

	workflow := newJobWorkflow(s.jobs)
	jobRow, err := workflow.createPending(ctx, input.UserID, ItemImportLinkJobKind, state.SourceURL, payload)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to create import job: %w", err)
	}

	if input.Replaces != nil {
		if err := s.claimRetry(ctx, *input.Replaces, jobRow.ID); err != nil {
			return ItemUpload{}, err
		}
	}

	outfitID, err := parseOptionalUUID(state.OutfitID)
	if err != nil {
		return ItemUpload{}, err
	}
	riverJobID, err := s.dispatcher.EnqueueImportLink(ctx, EnqueueImportLinkInput{
		UserID:    input.UserID,
		JobID:     jobRow.ID,
		SourceURL: state.SourceURL,
		PageHTML:  input.PageHTML,
		OutfitID:  outfitID,
	})
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to enqueue import link job", "job_id", jobRow.ID, "error", err)
		failed, markErr := workflow.markFailed(ctx, jobRow.ID, importFailedQueue)
		if markErr != nil {
			return ItemUpload{}, fmt.Errorf("failed to update failed import job %s: %w", jobRow.ID, markErr)
		}
		return itemUploadFromSnapshot(failed), nil
	}

	queued, err := workflow.markQueued(ctx, jobRow.ID, riverJobID)
	if err != nil {
		return ItemUpload{}, fmt.Errorf("failed to update queued import job %s: %w", jobRow.ID, err)
	}
	return itemUploadFromSnapshot(queued), nil
}

// Two concurrent retries both pass the status check, so only the one that claims the old job keeps its new job.
func (s *ProductImportService) claimRetry(ctx context.Context, oldJobID, newJobID uuid.UUID) error {
	claimed, err := s.jobs.ClaimImportRetry(ctx, oldJobID, newJobID)
	if err == nil && claimed {
		return nil
	}
	if delErr := s.jobs.DeleteJob(ctx, newJobID); delErr != nil {
		s.logger.ErrorContext(ctx, "failed to delete unclaimed retry job", "job_id", newJobID, "error", delErr)
	}
	if err != nil {
		return err
	}
	return ErrImportNotRetryable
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
				state.FailReason = string(importErr.Reason)
				if err := s.saveImportState(ctx, input.JobID, state); err != nil {
					s.logger.WarnContext(ctx, "failed to record import failure reason", "job_id", input.JobID, "error", err)
				}
			}
		}
		if _, err := workflow.markFailed(ctx, input.JobID, message); err != nil {
			retErr = fmt.Errorf("failed to mark job %s as failed after import error: %w", input.JobID, err)
		}
	}()

	if state.CreatedItemID != "" {
		return s.resumeImport(ctx, resumeImportInput{Workflow: workflow, Input: input, ItemID: state.CreatedItemID})
	}

	pasted := input.PageHTML != ""
	state.Pasted = pasted
	if err := s.setImportStage(ctx, setImportStageInput{JobID: input.JobID, State: &state, Stage: ImportStageFetching}); err != nil {
		return Item{}, err
	}
	page, err := s.fetchImportPage(ctx, input)
	if err != nil {
		if pasted {
			return Item{}, &ImportFailedError{Message: importFailedParse, Err: err}
		}
		return Item{}, fetchFailure(err)
	}

	if err := s.setImportStage(ctx, setImportStageInput{JobID: input.JobID, State: &state, Stage: ImportStageReading}); err != nil {
		return Item{}, err
	}
	details := s.preview(ctx, page).Details
	if importDetailsEmpty(details) {
		if pasted {
			return Item{}, &ImportFailedError{Message: importFailedNoDetailsIn, Reason: ImportFailNoDetails}
		}
		return Item{}, &ImportFailedError{Message: importFailedNoDetails, Reason: ImportFailNoDetails}
	}

	if err := s.setImportStage(ctx, setImportStageInput{JobID: input.JobID, State: &state, Stage: ImportStageSavingPhoto}); err != nil {
		return Item{}, err
	}
	imageURL := ""
	if len(details.ImageURLs) > 0 {
		imageURL, err = s.storeImage(ctx, userID, CreateItemFromLinkInput{ImageURL: details.ImageURLs[0]})
		if err != nil {
			s.logger.WarnContext(ctx, "failed to save imported product photo", "job_id", input.JobID, "error", err)
			imageURL = ""
		}
	}

	item, err := s.items.CreateItem(ctx, userID, CreateItemInput{
		Name:           firstNonEmpty(details.Title, "Untitled"),
		Description:    details.Description,
		Category:       details.Category,
		Brand:          details.Brand,
		Color:          details.Color,
		ImageURL:       imageURL,
		Price:          details.Price,
		SourceURL:      input.SourceURL,
		Materials:      SanitizeMaterials(details.Materials),
		WashingDetails: details.WashingDetails,
		IsDraft:        true,
	})
	if err != nil {
		return Item{}, fmt.Errorf("failed to create imported item: %w", err)
	}

	// Record the item first so a River retry after a later failure finishes this item instead of creating another.
	state.CreatedItemID = item.ID.String()
	state.PhotoMissing = imageURL == ""
	if err := s.saveImportState(ctx, input.JobID, state); err != nil {
		return Item{}, err
	}
	return s.finishImport(ctx, finishImportInput{Workflow: workflow, Input: input, Item: item})
}

type resumeImportInput struct {
	Workflow jobWorkflow
	Input    ProcessImportInput
	ItemID   string
}

func (s *ProductImportService) resumeImport(ctx context.Context, in resumeImportInput) (Item, error) {
	itemID, err := uuid.FromString(in.ItemID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to parse created item id %q: %w", in.ItemID, err)
	}
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to get imported item %s: %w", itemID, err)
	}
	return s.finishImport(ctx, finishImportInput{Workflow: in.Workflow, Input: in.Input, Item: item})
}

type finishImportInput struct {
	Workflow jobWorkflow
	Input    ProcessImportInput
	Item     Item
}

func (s *ProductImportService) finishImport(ctx context.Context, in finishImportInput) (Item, error) {
	item := in.Item
	if in.Input.OutfitID != nil {
		if err := s.outfits.AddItemToOutfit(ctx, *in.Input.OutfitID, item.ID); err != nil {
			s.logger.WarnContext(ctx, "failed to add imported item to outfit", "outfit_id", in.Input.OutfitID, "item_id", item.ID, "error", err)
		}
	}

	result, err := json.Marshal(map[string]any{"created_item_id": item.ID.String()})
	if err != nil {
		return Item{}, fmt.Errorf("failed to marshal job result: %w", err)
	}
	if err := in.Workflow.markCompleted(ctx, in.Input.JobID, result, "item", item.ID); err != nil {
		return Item{}, fmt.Errorf("failed to mark job %s as completed: %w", in.Input.JobID, err)
	}
	return item, nil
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

type setImportStageInput struct {
	JobID uuid.UUID
	State *jobpayloads.ImportLinkState
	Stage ImportStage
}

func (s *ProductImportService) setImportStage(ctx context.Context, input setImportStageInput) error {
	input.State.Stage = string(input.Stage)
	return s.saveImportState(ctx, input.JobID, *input.State)
}

func (s *ProductImportService) saveImportState(ctx context.Context, jobID uuid.UUID, state jobpayloads.ImportLinkState) error {
	payload, err := jobpayloads.MarshalImportLinkState(state)
	if err != nil {
		return err
	}
	if err := s.jobs.UpdateJobPayload(ctx, jobID, payload); err != nil {
		return fmt.Errorf("failed to update import job %s payload: %w", jobID, err)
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
