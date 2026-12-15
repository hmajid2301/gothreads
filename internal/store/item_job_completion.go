package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemTransactions) CompleteItemJob(ctx context.Context, input service.CompleteItemJobInput) (service.CompleteItemJobResult, error) {
	var result service.CompleteItemJobResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockCurrentUserForWrite(ctx); err != nil {
			return fmt.Errorf("failed to lock item job owner: %w", mapNotFound(err))
		}
		job, err := q.LockItemJob(ctx, db.LockItemJobParams{ID: input.JobID, UserID: input.UserID, Kind: input.Kind})
		if err != nil {
			return fmt.Errorf("failed to lock item job: %w", mapNotFound(err))
		}
		if job.Status == db.JobStatusCompleted {
			return nil
		}

		jobs := ItemUploadStore{queries: q}
		var state jobpayloads.ImportLinkState
		if input.Kind == service.ItemImportLinkJobKind {
			state, err = jobpayloads.UnmarshalImportLinkState(job.Payload)
			if err != nil {
				return err
			}
			if state.RetriedAs != "" {
				return nil
			}
		}
		item, err := itemForJob(ctx, q, itemForJobInput{completion: input, createdItemID: state.CreatedItemID})
		if err != nil {
			return err
		}
		if input.Kind == service.ItemImportLinkJobKind {
			patch := fmt.Appendf(nil, `{"stage":%q,"created_item_id":%q,"photo_missing":%t,"fail_reason":""}`,
				service.ImportStageDone, item.ID.String(), item.ImageURL == "")
			if err := jobs.UpdateJobPayload(ctx, input.JobID, patch); err != nil {
				return fmt.Errorf("failed to save import result payload: %w", err)
			}
		}
		if input.OutfitID != nil {
			result.AttachmentErr = pgx.BeginFunc(ctx, tx, func(savepoint pgx.Tx) error {
				return NewOutfitItemAppender(q.WithTx(savepoint)).AddItemToOutfit(ctx, *input.OutfitID, item.ID)
			})
		}

		if err := jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{
			ID: input.JobID, Result: fmt.Appendf(nil, `{"created_item_id":%q}`, item.ID.String()),
			ResourceType: "item", ResourceID: item.ID,
		}); err != nil {
			return fmt.Errorf("failed to complete item job: %w", err)
		}
		result.Item = item
		return nil
	})
	if err != nil {
		if result.Item.ID != uuid.Nil && JobCommitOutcomeUnknown(err) {
			err = errors.Join(service.ErrItemJobCommitUnknown, err)
		}
		return service.CompleteItemJobResult{}, fmt.Errorf("failed to save item job result: %w", err)
	}
	return result, nil
}

type itemForJobInput struct {
	completion    service.CompleteItemJobInput
	createdItemID string
}

func itemForJob(ctx context.Context, q *db.Queries, input itemForJobInput) (service.Item, error) {
	if input.createdItemID != "" {
		id, err := uuid.FromString(input.createdItemID)
		if err != nil {
			return service.Item{}, fmt.Errorf("failed to parse existing import item id: %w", err)
		}
		row, err := q.GetItem(ctx, id)
		if err != nil {
			return service.Item{}, fmt.Errorf("failed to get existing import item: %w", mapNotFound(err))
		}
		return service.ItemFromRow(row.Item), nil
	}

	params, err := service.ItemInsertParams(input.completion.UserID, input.completion.Item)
	if err != nil {
		return service.Item{}, err
	}
	item, err := q.CreateItem(ctx, params)
	if err != nil {
		return service.Item{}, fmt.Errorf("failed to create job item: %w", err)
	}
	return service.ItemFromRow(item), nil
}

func JobCommitOutcomeUnknown(err error) bool {
	if err == nil || errors.Is(err, pgx.ErrTxCommitRollback) || pgconn.SafeToRetry(err) {
		return false
	}
	var pgErr *pgconn.PgError
	// A nonfatal server rejection means COMMIT did not apply, except for statement_completion_unknown.
	return !errors.As(err, &pgErr) || pgErr.SeverityUnlocalized != "ERROR" || pgErr.Code == "40003" || pgErr.Code == "08007"
}
