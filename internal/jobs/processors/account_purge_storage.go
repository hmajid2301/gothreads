package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
)

type AccountStoragePurger interface {
	PurgeStorage(ctx context.Context, userID uuid.UUID) (int, error)
}

type AccountPurgeStorage struct {
	Logger *slog.Logger
	Svc    AccountStoragePurger
}

func (p *AccountPurgeStorage) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.AccountPurgeStorageJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal account purge payload: %w", err)
	}
	n, err := p.Svc.PurgeStorage(ctx, payload.UserID)
	if err != nil {
		return err
	}
	p.Logger.InfoContext(ctx, "purged deleted account storage", slog.String("user_id", payload.UserID.String()), slog.Int("objects", n))
	return nil
}
