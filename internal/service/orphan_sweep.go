package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"gothreads/internal/service/imageprocessing"
)

const (
	OrphanPhotoMinAge    = 7 * 24 * time.Hour
	OrphanPhotoDeleteCap = 500
)

type StoredObject struct {
	Key          string
	Size         int64
	LastModified time.Time
}

type OrphanSweepStore interface {
	ListReferencedImageKeys(ctx context.Context) ([]string, error)
}

type OrphanSweepObjects interface {
	ListObjects(ctx context.Context, prefix string) ([]StoredObject, error)
	DeleteImage(ctx context.Context, key string) error
}

type NewOrphanSweepInput struct {
	Store   OrphanSweepStore
	Objects OrphanSweepObjects
	Logger  *slog.Logger
	Meter   metric.Meter
	Delete  bool
	Now     func() time.Time
}

type OrphanSweep struct {
	store   OrphanSweepStore
	objects OrphanSweepObjects
	logger  *slog.Logger
	delete  bool
	now     func() time.Time
	found   metric.Int64Counter
	bytes   metric.Int64Counter
	deleted metric.Int64Counter
}

type OrphanSweepResult struct {
	Found   int
	Bytes   int64
	Deleted int
}

type orphanPhoto struct {
	StoredObject
	prefix string
}

func NewOrphanSweep(in NewOrphanSweepInput) (*OrphanSweep, error) {
	s := &OrphanSweep{store: in.Store, objects: in.Objects, logger: in.Logger, delete: in.Delete, now: in.Now}
	if s.now == nil {
		s.now = time.Now
	}
	var err error
	if s.found, err = in.Meter.Int64Counter("storage_orphan_photos_found_total"); err != nil {
		return nil, fmt.Errorf("failed to create orphan photo counter: %w", err)
	}
	if s.bytes, err = in.Meter.Int64Counter("storage_orphan_photos_bytes_total", metric.WithUnit("By")); err != nil {
		return nil, fmt.Errorf("failed to create orphan photo bytes counter: %w", err)
	}
	if s.deleted, err = in.Meter.Int64Counter("storage_orphan_photos_deleted_total"); err != nil {
		return nil, fmt.Errorf("failed to create orphan photo delete counter: %w", err)
	}
	return s, nil
}

func (s *OrphanSweep) Run(ctx context.Context) (OrphanSweepResult, error) {
	var result OrphanSweepResult
	referenced, err := s.referenced(ctx)
	if err != nil {
		return result, err
	}
	cutoff := s.now().Add(-OrphanPhotoMinAge)
	var orphans []orphanPhoto
	for _, prefix := range ImagePrefixes {
		objects, err := s.objects.ListObjects(ctx, prefix)
		if err != nil {
			return result, fmt.Errorf("failed to list stored photos: %w", err)
		}
		for _, obj := range objects {
			if !obj.LastModified.Before(cutoff) || referenced[imageBaseKey(obj.Key)] {
				continue
			}
			orphans = append(orphans, orphanPhoto{StoredObject: obj, prefix: strings.TrimSuffix(prefix, "/")})
		}
	}

	for _, o := range orphans {
		attrs := metric.WithAttributes(attribute.String("prefix", o.prefix))
		s.found.Add(ctx, 1, attrs)
		s.bytes.Add(ctx, o.Size, attrs)
		result.Found++
		result.Bytes += o.Size
		s.logger.InfoContext(ctx, "found orphan photo",
			slog.String("key", o.Key), slog.String("prefix", o.prefix), slog.Int64("bytes", o.Size), slog.Time("last_modified", o.LastModified))
	}

	var errs []error
	if s.delete && len(orphans) > 0 {
		result.Deleted, errs = s.deleteOrphans(ctx, orphans)
	}
	s.logger.InfoContext(ctx, "orphan photo sweep finished",
		slog.Int("found", result.Found), slog.Int64("bytes", result.Bytes), slog.Int("deleted", result.Deleted), slog.Bool("delete_enabled", s.delete))
	return result, errors.Join(errs...)
}

func (s *OrphanSweep) deleteOrphans(ctx context.Context, orphans []orphanPhoto) (int, []error) {
	// Re-read so a row that started using a key during the listing keeps it.
	referenced, err := s.referenced(ctx)
	if err != nil {
		return 0, []error{err}
	}
	var errs []error
	deleted := 0
	for _, o := range orphans {
		if deleted >= OrphanPhotoDeleteCap {
			s.logger.InfoContext(ctx, "orphan photo delete cap reached", slog.Int("cap", OrphanPhotoDeleteCap))
			break
		}
		if referenced[imageBaseKey(o.Key)] {
			continue
		}
		if err := s.objects.DeleteImage(ctx, o.Key); err != nil {
			s.logger.WarnContext(ctx, "failed to delete orphan photo", slog.String("key", o.Key), slog.Any("error", err))
			errs = append(errs, fmt.Errorf("failed to delete orphan photo %s: %w", o.Key, err))
			continue
		}
		deleted++
		s.deleted.Add(ctx, 1, metric.WithAttributes(attribute.String("prefix", o.prefix)))
		s.logger.InfoContext(ctx, "deleted orphan photo", slog.String("key", o.Key), slog.String("prefix", o.prefix), slog.Int64("bytes", o.Size))
	}
	return deleted, errs
}

func (s *OrphanSweep) referenced(ctx context.Context) (map[string]bool, error) {
	keys, err := s.store.ListReferencedImageKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list referenced photos: %w", err)
	}
	referenced := make(map[string]bool, len(keys))
	for _, key := range keys {
		referenced[key] = true
	}
	return referenced, nil
}

func imageBaseKey(key string) string {
	for _, suffix := range imageprocessing.ThumbnailKeys("", imageprocessing.ThumbnailWidth) {
		if base, ok := strings.CutSuffix(key, suffix); ok {
			return base
		}
	}
	return key
}
