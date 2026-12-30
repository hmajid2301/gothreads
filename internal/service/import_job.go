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
)

const (
	importLinkImageMaxBytes = 256 << 10
	importFailedMessage     = "The import failed and nothing was changed."
)

type RunImportInput struct {
	UserID   uuid.UUID
	ImportID uuid.UUID
}

func (s *ImportService) Run(ctx context.Context, in RunImportInput) error {
	imp, err := s.Get(ctx, in.ImportID)
	if err != nil {
		return err
	}
	if imp.Status != ImportRunning {
		return fmt.Errorf("failed to run import %s: status is %s: %w", imp.ID, imp.Status, ErrImportNotReady)
	}

	if err := s.run(ctx, in, imp); err != nil {
		s.logger.ErrorContext(ctx, "import failed", slog.String("import_id", imp.ID.String()), slog.Any("error", err))
		return errors.Join(err, s.fail(context.WithoutCancel(ctx), imp))
	}
	return nil
}

func (s *ImportService) fail(ctx context.Context, imp Import) error {
	err := s.store.FinishImport(ctx, FinishImportInput{
		ID: imp.ID, Status: ImportFailed, Stage: ImportStepFailed, Error: importFailedMessage,
	})
	if errors.Is(err, ErrImportNotRunning) {
		err = nil
	}
	if imp.ZipKey == "" {
		return err
	}
	if _, delErr := s.objects.DeleteKeys(ctx, []string{imp.ZipKey}); delErr != nil {
		s.logger.WarnContext(ctx, "failed to delete staged import", slog.String("import_id", imp.ID.String()), slog.Any("error", delErr))
	}
	return err
}

func (s *ImportService) run(ctx context.Context, in RunImportInput, imp Import) error {
	if n, err := s.store.CancelUserJobs(ctx, in.UserID); err != nil {
		return fmt.Errorf("failed to cancel queued jobs: %w", err)
	} else if n > 0 {
		s.logger.InfoContext(ctx, "cancelled jobs before import", slog.Int("count", n))
	}

	if err := s.stage(ctx, imp.ID, ImportStepBackingUp); err != nil {
		return err
	}
	if err := s.backup(ctx, in); err != nil {
		return err
	}

	tmp, err := s.download(ctx, imp.ZipKey)
	if err != nil {
		return err
	}
	defer removeTemp(tmp)
	info, err := tmp.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat staged import: %w", err)
	}
	archive, problems, err := OpenImportArchive(tmp, info.Size())
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("failed to open staged import: %s", problems[0])
	}
	if errs, _ := ValidateExport(&archive.Export, archive); len(errs) > 0 {
		return fmt.Errorf("failed to validate staged import: %s", errs[0])
	}

	oldKeys, err := s.store.ImageKeys(ctx)
	if err != nil {
		return fmt.Errorf("failed to list current image keys: %w", err)
	}

	if err := s.stage(ctx, imp.ID, ImportStepPhotos); err != nil {
		return err
	}
	export := archive.Export
	RemapExport(&export)
	ConvertCalendarPieces(&export)
	uploaded, err := s.uploadImages(ctx, uploadImagesInput{UserID: in.UserID, Archive: archive, Export: &export})
	if err != nil {
		s.deleteUploaded(ctx, uploaded)
		return err
	}

	if err := s.stage(ctx, imp.ID, ImportStepReplacing); err != nil {
		s.deleteUploaded(ctx, uploaded)
		return err
	}
	if err := s.store.ReplaceAccount(ctx, ReplaceAccountInput{UserID: in.UserID, Export: export, PurgeKeys: oldKeys}); err != nil {
		s.deleteUploaded(ctx, uploaded)
		return fmt.Errorf("failed to replace account data: %w", err)
	}

	// The account is replaced from here on; later failures are logged, not
	// reported, and must not be cut short by the job timeout.
	ctx = context.WithoutCancel(ctx)
	_ = s.stage(ctx, imp.ID, ImportStepCleaning)
	s.queueEmbeds(ctx, in.UserID, export.Items)
	if _, err := s.objects.DeleteKeys(ctx, []string{imp.ZipKey}); err != nil {
		s.logger.WarnContext(ctx, "failed to delete staged import", slog.Any("error", err))
	}
	if err := s.store.FinishImport(ctx, FinishImportInput{ID: imp.ID, Status: ImportDone, Stage: ImportStepDone}); err != nil {
		s.logger.ErrorContext(ctx, "failed to mark import done", slog.Any("error", err))
	}
	return nil
}

func (s *ImportService) stage(ctx context.Context, id uuid.UUID, stage ImportStep) error {
	if err := s.store.SetImportStage(ctx, id, stage); err != nil {
		return fmt.Errorf("failed to set import stage %s: %w", stage, err)
	}
	return nil
}

func (s *ImportService) backup(ctx context.Context, in RunImportInput) error {
	export, err := s.exporter.Export(ctx)
	if err != nil {
		return fmt.Errorf("failed to export backup: %w", err)
	}
	tmp, err := os.CreateTemp("", "gothreads-backup-*.zip")
	if err != nil {
		return fmt.Errorf("failed to create backup file: %w", err)
	}
	defer removeTemp(tmp)
	if err := WriteExportZip(ctx, tmp, WriteExportZipInput{Export: export, Images: s.objects, Logger: s.logger, Strict: true}); err != nil {
		return fmt.Errorf("failed to write backup: %w", err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("failed to rewind backup: %w", err)
	}
	key := fmt.Sprintf("backups/%s/%s.zip", in.UserID, in.ImportID)
	if err := s.objects.PutFile(ctx, key, tmp, importContentTypeZip); err != nil {
		return fmt.Errorf("failed to upload backup: %w", err)
	}
	if err := s.store.SetImportBackup(ctx, SetImportBackupInput{ID: in.ImportID, Key: key, ExpiresAt: s.now().Add(ImportBackupTTL)}); err != nil {
		return fmt.Errorf("failed to record backup: %w", err)
	}
	return nil
}

func (s *ImportService) queueEmbeds(ctx context.Context, userID uuid.UUID, items []ExportItem) {
	if s.embeds == nil {
		return
	}
	for _, item := range items {
		if item.Image == nil || item.Image.Key == "" {
			continue
		}
		if err := s.embeds.EnqueueItemEmbed(ctx, EnqueueItemEmbedInput{UserID: userID, ItemID: item.ID, Backfill: true}); err != nil {
			s.logger.WarnContext(ctx, "failed to queue embedding after import", slog.String("item_id", item.ID.String()), slog.Any("error", err))
		}
	}
}

func (s *ImportService) deleteUploaded(ctx context.Context, keys []string) {
	if len(keys) == 0 {
		return
	}
	if _, err := s.objects.DeleteKeys(context.WithoutCancel(ctx), keys); err != nil {
		s.logger.ErrorContext(ctx, "failed to delete uploaded import photos", slog.Int("count", len(keys)), slog.Any("error", err))
	}
}

type uploadImagesInput struct {
	UserID  uuid.UUID
	Archive *ImportArchive
	Export  *Export
}

// Old keys are never reused, so the purge of the replaced rows can't hit a restored photo.
func (s *ImportService) uploadImages(ctx context.Context, in uploadImagesInput) ([]string, error) {
	var uploaded []string
	put := func(img *ExportImage, keyFor func(ext string) string) error {
		if img == nil {
			return nil
		}
		file := img.File
		img.Key, img.URL, img.File = "", "", ""
		if file == "" {
			return nil
		}
		data, media, err := in.Archive.ReadImage(file)
		if err != nil {
			s.logger.WarnContext(ctx, "skipping import photo", slog.String("file", file), slog.Any("error", err))
			return nil
		}
		key := keyFor(media.Extension)
		if err := s.objects.PutImage(ctx, key, data, media.ContentType); err != nil {
			return fmt.Errorf("failed to upload %s: %w", file, err)
		}
		uploaded = append(uploaded, key)
		img.Key, img.URL = key, fmt.Sprintf("/images/%s", key)
		return nil
	}
	e := in.Export
	user := in.UserID

	for i := range e.Items {
		item := &e.Items[i]
		if err := put(item.Image, func(ext string) string { return ItemImageKey(user, ext) }); err != nil {
			return uploaded, err
		}
		if item.Image != nil && item.Image.Key == "" {
			item.Image = nil
		}
		for j := range item.Photos {
			if err := put(&item.Photos[j], func(ext string) string { return ItemPhotoKey(user, item.ID, ext) }); err != nil {
				return uploaded, err
			}
		}
		for j := range item.FitPhotos {
			if err := put(&item.FitPhotos[j].Image, func(ext string) string { return FitPhotoKey(user, item.ID, ext) }); err != nil {
				return uploaded, err
			}
		}
	}
	for i := range e.Fit.Guides {
		if err := put(e.Fit.Guides[i].Image, func(ext string) string { return FitGuideKey(user, ext) }); err != nil {
			return uploaded, err
		}
	}
	for i := range e.Repairs {
		repair := &e.Repairs[i]
		for j := range repair.Photos {
			if err := put(&repair.Photos[j].Image, func(ext string) string { return RepairPhotoKey(user, repair.ID, ext) }); err != nil {
				return uploaded, err
			}
		}
	}
	for i := range e.Outfits {
		outfit := &e.Outfits[i]
		for j := range outfit.Photos {
			if err := put(&outfit.Photos[j], func(ext string) string { return OutfitPhotoKey(outfit.ID, ext) }); err != nil {
				return uploaded, err
			}
		}
	}
	for i := range e.Calendar {
		day := &e.Calendar[i]
		date, _ := time.Parse(time.DateOnly, day.Date)
		if err := put(day.Photo, func(ext string) string { return CalendarPhotoKey(date, ext) }); err != nil {
			return uploaded, err
		}
		if day.Photo != nil && day.Photo.Key == "" {
			day.Photo = nil
		}
	}
	s.loadWishlistImages(ctx, in.Archive, e)
	return uploaded, nil
}

func (s *ImportService) loadWishlistImages(ctx context.Context, archive *ImportArchive, e *Export) {
	read := func(img *ExportImage, allowed []string, maxBytes int) {
		file := img.File
		img.Data, img.File, img.Key, img.URL = nil, "", "", ""
		if file == "" {
			return
		}
		data, media, err := archive.ReadImage(file)
		if err != nil || len(data) > maxBytes || !containsString(allowed, media.ContentType) {
			s.logger.WarnContext(ctx, "skipping wishlist photo", slog.String("file", file), slog.Any("error", err))
			return
		}
		img.Data, img.ContentType = data, media.ContentType
	}
	for i := range e.Wishlist {
		want := &e.Wishlist[i]
		photos := want.Photos[:0]
		for _, p := range want.Photos {
			read(&p.Image, []string{"image/jpeg", "image/png", "image/webp"}, importMaxImageBytes)
			if len(p.Image.Data) > 0 {
				photos = append(photos, p)
			}
		}
		want.Photos = photos
		for j := range want.Links {
			link := &want.Links[j]
			if link.PreviewImage == nil {
				continue
			}
			read(link.PreviewImage, []string{"image/jpeg", "image/png"}, importLinkImageMaxBytes)
			if len(link.PreviewImage.Data) == 0 {
				link.PreviewImage = nil
			}
		}
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
