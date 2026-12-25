package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
)

type AccountImporter interface {
	Run(ctx context.Context, in service.RunImportInput) error
}

type AccountImport struct {
	Svc AccountImporter
}

func (p *AccountImport) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.AccountImportJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal account import payload: %w", err)
	}
	return p.Svc.Run(ctx, service.RunImportInput{UserID: payload.UserID, ImportID: payload.ImportID})
}
