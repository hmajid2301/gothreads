package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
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
	// Strict fails on any read error except a missing object, so a backup
	// never silently drops a photo that is about to be purged.
	Strict bool
}

func WriteExportZip(ctx context.Context, w io.Writer, input WriteExportZipInput) error {
	export := input.Export
	zw := zip.NewWriter(w)

	writeFile := func(file string, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: file, Method: zip.Store})
		if err != nil {
			return fmt.Errorf("failed to add %s to export zip: %w", file, err)
		}
		if _, err := f.Write(data); err != nil {
			return fmt.Errorf("failed to write %s to export zip: %w", file, err)
		}
		return nil
	}
	writeData := func(img *ExportImage, file string) error {
		if img == nil || len(img.Data) == 0 {
			return nil
		}
		img.File = file
		return writeFile(file, img.Data)
	}
	writePhoto := func(img *ExportImage, file string) error {
		if img == nil || img.Key == "" {
			return nil
		}
		img.File = file
		data, _, err := input.Images.GetImage(ctx, img.Key)
		if err != nil {
			if input.Strict && !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("failed to read %s: %w", img.Key, err)
			}
			if input.Logger != nil {
				input.Logger.WarnContext(ctx, "export photo missing", slog.String("key", img.Key), slog.Any("error", err))
			}
			export.MissingFiles = append(export.MissingFiles, file)
			img.File = ""
			return nil
		}
		return writeFile(file, data)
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
		if err := writePhoto(day.Photo, fmt.Sprintf("photos/calendar/%s%s", day.ID, keyExt(day.Photo))); err != nil {
			return err
		}
	}
	for i := range export.Fit.Guides {
		guide := &export.Fit.Guides[i]
		if err := writePhoto(guide.Image, fmt.Sprintf("photos/fit-guides/%s%s", guide.ID, keyExt(guide.Image))); err != nil {
			return err
		}
	}
	for i := range export.Repairs {
		repair := &export.Repairs[i]
		for j := range repair.Photos {
			p := &repair.Photos[j].Image
			if err := writePhoto(p, fmt.Sprintf("photos/repairs/%s/%s%s", repair.ID, photoName(p), keyExt(p))); err != nil {
				return err
			}
		}
	}
	for i := range export.Wishlist {
		want := &export.Wishlist[i]
		for j := range want.Photos {
			p := &want.Photos[j].Image
			if err := writeData(p, fmt.Sprintf("photos/wishlist/%s/%s%s", want.ID, p.ID, contentTypeExt(p.ContentType))); err != nil {
				return err
			}
		}
		for j := range want.Links {
			link := &want.Links[j]
			if link.PreviewImage == nil {
				continue
			}
			if err := writeData(link.PreviewImage, fmt.Sprintf("photos/wishlist/links/%s/preview%s", link.ID, contentTypeExt(link.PreviewImage.ContentType))); err != nil {
				return err
			}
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

func contentTypeExt(contentType string) string {
	switch contentType {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/avif":
		return ".avif"
	default:
		return ".jpg"
	}
}
