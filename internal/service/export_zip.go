package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
)

const exportJSONName = "export.json"

type ExportImageReader interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
}

type WriteExportZipInput struct {
	Export Export
	Images ExportImageReader
	Logger *slog.Logger
}

func WriteExportZip(ctx context.Context, w io.Writer, input WriteExportZipInput) error {
	export := input.Export
	zw := zip.NewWriter(w)

	writePhoto := func(img *ExportImage, file string) error {
		if img == nil || img.Key == "" {
			return nil
		}
		img.File = file
		data, _, err := input.Images.GetImage(ctx, img.Key)
		if err != nil {
			if input.Logger != nil {
				input.Logger.WarnContext(ctx, "export photo missing", slog.String("key", img.Key), slog.Any("error", err))
			}
			export.MissingFiles = append(export.MissingFiles, file)
			img.File = ""
			return nil
		}
		f, err := zw.CreateHeader(&zip.FileHeader{Name: file, Method: zip.Store})
		if err != nil {
			return fmt.Errorf("failed to add %s to export zip: %w", file, err)
		}
		if _, err := f.Write(data); err != nil {
			return fmt.Errorf("failed to write %s to export zip: %w", file, err)
		}
		return nil
	}

	for i := range export.Items {
		item := &export.Items[i]
		if err := writePhoto(item.Image, fmt.Sprintf("photos/items/%s/cover%s", item.ID, keyExt(item.Image))); err != nil {
			return err
		}
		for j := range item.Photos {
			p := &item.Photos[j]
			if err := writePhoto(p, fmt.Sprintf("photos/items/%s/%s%s", item.ID, photoName(p), keyExt(p))); err != nil {
				return err
			}
		}
	}
	for i := range export.Items {
		item := &export.Items[i]
		for j := range item.FitPhotos {
			p := &item.FitPhotos[j]
			if err := writePhoto(&p.Image, fmt.Sprintf("photos/fit/%s/%s%s", item.ID, p.Pose, keyExt(&p.Image))); err != nil {
				return err
			}
		}
	}
	for i := range export.Outfits {
		outfit := &export.Outfits[i]
		for j := range outfit.Photos {
			p := &outfit.Photos[j]
			if err := writePhoto(p, fmt.Sprintf("photos/outfits/%s/%s%s", outfit.ID, photoName(p), keyExt(p))); err != nil {
				return err
			}
		}
	}
	for i := range export.Calendar {
		day := &export.Calendar[i]
		if err := writePhoto(day.Photo, fmt.Sprintf("photos/calendar/%s%s", day.Date, keyExt(day.Photo))); err != nil {
			return err
		}
	}

	f, err := zw.Create(exportJSONName)
	if err != nil {
		return fmt.Errorf("failed to add %s to export zip: %w", exportJSONName, err)
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(export); err != nil {
		return fmt.Errorf("failed to write %s to export zip: %w", exportJSONName, err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("failed to finish export zip: %w", err)
	}
	return nil
}

func keyExt(img *ExportImage) string {
	if img == nil {
		return ""
	}
	return strings.ToLower(path.Ext(img.Key))
}

func photoName(img *ExportImage) string {
	if img.ID.IsNil() {
		return strings.TrimSuffix(path.Base(img.Key), path.Ext(img.Key))
	}
	return img.ID.String()
}
