package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"gothreads/internal/jobpayloads"
)

type AccountKeyPurger interface {
	PurgeKeys(ctx context.Context, keys []string) (int, error)
}

type AccountPurgeKeys struct {
	Logger *slog.Logger
	Svc    AccountKeyPurger
}

func (p *AccountPurgeKeys) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.AccountPurgeKeysJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal purge keys payload: %w", err)
	}
	n, err := p.Svc.PurgeKeys(ctx, payload.Keys)
	if err != nil {
		return err
	}
	p.Logger.InfoContext(ctx, "purged storage keys", slog.Int("keys", len(payload.Keys)), slog.Int("objects", n))
	return nil
}
