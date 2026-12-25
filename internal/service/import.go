package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
)

const (
	ImportJobKind        = "account.import"
	ImportConfirmWord    = "REPLACE"
	ImportBackupTTL      = 7 * 24 * time.Hour
	ImportJobTimeout     = time.Hour
	importContentTypeZip = "application/zip"
)

var (
	ErrImportNotReady   = errors.New("import can't be started")
	ErrImportRunning    = errors.New("an import is already running")
	ErrImportNotRunning = errors.New("import is no longer running")
)

type ImportStatus string

const (
	ImportUploaded ImportStatus = "uploaded"
	ImportRunning  ImportStatus = "running"
	ImportDone     ImportStatus = "done"
	ImportFailed   ImportStatus = "failed"
)

type ImportStep string

const (
	ImportStepQueued    ImportStep = "queued"
	ImportStepBackingUp ImportStep = "backing_up"
	ImportStepPhotos    ImportStep = "uploading_photos"
	ImportStepReplacing ImportStep = "replacing_data"
	ImportStepCleaning  ImportStep = "cleaning_up"
	ImportStepDone      ImportStep = "done"
	ImportStepFailed    ImportStep = "failed"
)

var ImportSteps = []ImportStep{ImportStepBackingUp, ImportStepPhotos, ImportStepReplacing, ImportStepCleaning, ImportStepDone}

func (s ImportStep) Label() string {
	switch s {
	case ImportStepQueued:
		return "Waiting to start"
	case ImportStepBackingUp:
		return "Backing up"
	case ImportStepPhotos:
		return "Uploading photos"
	case ImportStepReplacing:
		return "Replacing data"
	case ImportStepCleaning:
		return "Cleaning up"
	case ImportStepDone:
		return "Done"
	case ImportStepFailed:
		return "Failed"
	default:
		return string(s)
	}
}

type Import struct {
	ID              uuid.UUID
	Status          ImportStatus
	Stage           ImportStep
	ZipKey          string
	BackupKey       string
	Summary         ImportSummary
	Error           string
	CreatedAt       time.Time
	FinishedAt      *time.Time
	BackupExpiresAt *time.Time
}

func (i Import) CanConfirm() bool {
	return i.Status == ImportUploaded && i.ZipKey != "" && len(i.Summary.Errors) == 0
}

type ImportSummary struct {
	Version     int          `json:"version"`
	ExportedAt  time.Time    `json:"exported_at"`
	Counts      ImportCounts `json:"counts"`
	NotInExport []string     `json:"not_in_export,omitempty"`
	Warnings    []string     `json:"warnings,omitempty"`
	MoreWarns   int          `json:"more_warnings,omitempty"`
	Errors      []string     `json:"errors,omitempty"`
	MoreErrors  int          `json:"more_errors,omitempty"`
}

type ImportCounts struct {
	Items           int `json:"items"`
	Outfits         int `json:"outfits"`
	Wears           int `json:"wears"`
	CalendarEntries int `json:"calendar_entries"`
	Collections     int `json:"collections"`
	Trips           int `json:"trips"`
	Wishlist        int `json:"wishlist"`
	Repairs         int `json:"repairs"`
	FitData         int `json:"fit_data"`
	Photos          int `json:"photos"`
}

type CreateImportInput struct {
	ID      uuid.UUID
	ZipKey  string
	Summary ImportSummary
}

type SetImportBackupInput struct {
	ID        uuid.UUID
	Key       string
	ExpiresAt time.Time
}

type FinishImportInput struct {
	ID     uuid.UUID
	Status ImportStatus
	Stage  ImportStep
	Error  string
	ZipKey string
}

type ReplaceAccountInput struct {
	UserID    uuid.UUID
	Export    Export
	PurgeKeys []string
}

type ImportCleanupWork string

const (
	ImportCleanupStaleUpload   ImportCleanupWork = "stale_upload"
	ImportCleanupExpiredBackup ImportCleanupWork = "expired_backup"
	ImportCleanupStuckRunning  ImportCleanupWork = "stuck_running"
)

type ImportCleanupTask struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Work   ImportCleanupWork
}

type ImportStore interface {
	CreateImport(ctx context.Context, in CreateImportInput) (Import, error)
	GetImport(ctx context.Context, id uuid.UUID) (Import, error)
	ListImportBackups(ctx context.Context) ([]Import, error)
	StartImport(ctx context.Context, id uuid.UUID) error
	SetImportStage(ctx context.Context, id uuid.UUID, stage ImportStep) error
	SetImportBackup(ctx context.Context, in SetImportBackupInput) error
	FinishImport(ctx context.Context, in FinishImportInput) error
	ImportRunning(ctx context.Context) (bool, error)
	ImageKeys(ctx context.Context) ([]string, error)
	CancelUserJobs(ctx context.Context, userID uuid.UUID) (int, error)
	ReplaceAccount(ctx context.Context, in ReplaceAccountInput) error
	ListImportCleanup(ctx context.Context, batch int) ([]ImportCleanupTask, error)
	DeleteStaleImport(ctx context.Context, id uuid.UUID) error
	ClearImportBackup(ctx context.Context, id uuid.UUID) error
	FailStuckImport(ctx context.Context, id uuid.UUID) (bool, error)
}

type ImportObjects interface {
	PutFile(ctx context.Context, key string, body io.ReadSeeker, contentType string) error
	OpenObject(ctx context.Context, key string) (io.ReadCloser, error)
	PutImage(ctx context.Context, key string, data []byte, contentType string) error
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	DeleteKeys(ctx context.Context, keys []string) (int, error)
}

type ImportExporter interface {
	Export(ctx context.Context) (Export, error)
}

type ImportService struct {
	logger   *slog.Logger
	store    ImportStore
	objects  ImportObjects
	exporter ImportExporter
	embeds   ItemEmbedEnqueuer
	now      func() time.Time
}

type NewImportServiceInput struct {
	Logger   *slog.Logger
	Store    ImportStore
	Objects  ImportObjects
	Exporter ImportExporter
}

func NewImportService(in NewImportServiceInput) *ImportService {
	return &ImportService{logger: in.Logger, store: in.Store, objects: in.Objects, exporter: in.Exporter, now: time.Now}
}

func (s *ImportService) WithEmbeds(embeds ItemEmbedEnqueuer) *ImportService {
	s.embeds = embeds
	return s
}

func (s *ImportService) Get(ctx context.Context, id uuid.UUID) (Import, error) {
	imp, err := s.store.GetImport(ctx, id)
	if err != nil {
		return Import{}, fmt.Errorf("failed to get import %s: %w", id, err)
	}
	return imp, nil
}

func (s *ImportService) Backups(ctx context.Context) ([]Import, error) {
	backups, err := s.store.ListImportBackups(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list import backups: %w", err)
	}
	return backups, nil
}

func (s *ImportService) Running(ctx context.Context) (bool, error) {
	running, err := s.store.ImportRunning(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to check for a running import: %w", err)
	}
	return running, nil
}

func (s *ImportService) Stage(ctx context.Context, file *os.File) (Import, error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated {
		return Import{}, ErrNotFound
	}
	info, err := file.Stat()
	if err != nil {
		return Import{}, fmt.Errorf("failed to stat import file: %w", err)
	}
	summary, err := InspectImport(file, info.Size())
	if err != nil {
		return Import{}, err
	}

	id := uuid.Must(uuid.NewV7())
	zipKey := ""
	if len(summary.Errors) == 0 {
		zipKey = fmt.Sprintf("imports/%s/%s.zip", user.UserID, id)
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return Import{}, fmt.Errorf("failed to rewind import file: %w", err)
		}
		if err := s.objects.PutFile(ctx, zipKey, file, importContentTypeZip); err != nil {
			return Import{}, fmt.Errorf("failed to stage import: %w", err)
		}
	}
	imp, err := s.store.CreateImport(ctx, CreateImportInput{ID: id, ZipKey: zipKey, Summary: summary})
	if err != nil {
		return Import{}, fmt.Errorf("failed to create import: %w", err)
	}
	return imp, nil
}

func (s *ImportService) Restore(ctx context.Context, id uuid.UUID) (Import, error) {
	imp, err := s.Get(ctx, id)
	if err != nil {
		return Import{}, err
	}
	if imp.BackupKey == "" || imp.BackupExpiresAt == nil || imp.BackupExpiresAt.Before(s.now()) {
		return Import{}, ErrNotFound
	}
	tmp, err := s.download(ctx, imp.BackupKey)
	if err != nil {
		return Import{}, err
	}
	defer removeTemp(tmp)
	return s.Stage(ctx, tmp)
}

func (s *ImportService) OpenBackup(ctx context.Context, id uuid.UUID) (io.ReadCloser, Import, error) {
	imp, err := s.Get(ctx, id)
	if err != nil {
		return nil, Import{}, err
	}
	if imp.BackupKey == "" || imp.BackupExpiresAt == nil || imp.BackupExpiresAt.Before(s.now()) {
		return nil, Import{}, ErrNotFound
	}
	body, err := s.objects.OpenObject(ctx, imp.BackupKey)
	if err != nil {
		return nil, Import{}, fmt.Errorf("failed to open backup: %w", err)
	}
	return body, imp, nil
}

func (s *ImportService) Confirm(ctx context.Context, id uuid.UUID) error {
	imp, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if !imp.CanConfirm() {
		return ErrImportNotReady
	}
	if err := s.store.StartImport(ctx, id); err != nil {
		return fmt.Errorf("failed to start import: %w", err)
	}
	return nil
}

func InspectImport(r io.ReaderAt, size int64) (ImportSummary, error) {
	archive, problems, err := OpenImportArchive(r, size)
	if err != nil {
		return ImportSummary{}, err
	}
	if len(problems) > 0 {
		var summary ImportSummary
		summary.Errors, summary.MoreErrors = capProblems(problems)
		return summary, nil
	}
	errs, warnings := ValidateExport(&archive.Export, archive)
	return summarise(archive, errs, warnings), nil
}

func summarise(archive *ImportArchive, errs, warnings []string) ImportSummary {
	e := &archive.Export
	summary := ImportSummary{
		Version:     e.Version,
		ExportedAt:  e.ExportedAt,
		NotInExport: ImportNotInExport(e.Version),
		Counts: ImportCounts{
			Items: len(e.Items), Outfits: len(e.Outfits), Wears: len(e.WearHistory), CalendarEntries: len(e.Calendar),
			Collections: len(e.Collections), Trips: len(e.Trips), Wishlist: len(e.Wishlist), Repairs: len(e.Repairs),
			FitData: len(e.Fit.Guides) + len(e.Fit.Rules) + len(e.Fit.Checks) + len(e.Fit.Events),
		},
	}
	forEachExportImage(e, func(img *ExportImage) {
		if img.File != "" && archive.Has(img.File) {
			summary.Counts.Photos++
		}
	})
	summary.Errors, summary.MoreErrors = capProblems(errs)
	summary.Warnings, summary.MoreWarns = capProblems(warnings)
	return summary
}

func capProblems(problems []string) ([]string, int) {
	if len(problems) <= ImportMaxListedProblems {
		return problems, 0
	}
	return problems[:ImportMaxListedProblems], len(problems) - ImportMaxListedProblems
}

func (s *ImportService) download(ctx context.Context, key string) (*os.File, error) {
	body, err := s.objects.OpenObject(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", key, err)
	}
	defer func() { _ = body.Close() }()
	tmp, err := os.CreateTemp("", "gothreads-import-*.zip")
	if err != nil {
		return nil, fmt.Errorf("failed to create import temp file: %w", err)
	}
	if _, err := io.Copy(tmp, body); err != nil {
		removeTemp(tmp)
		return nil, fmt.Errorf("failed to download %s: %w", key, err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		removeTemp(tmp)
		return nil, fmt.Errorf("failed to rewind %s: %w", key, err)
	}
	return tmp, nil
}

func removeTemp(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}
