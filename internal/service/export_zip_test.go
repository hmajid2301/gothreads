package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitWriteExportZip(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	itemPhotoID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	outfitPhotoID := uuid.Must(uuid.NewV7())

	export := func() service.Export {
		return service.Export{
			Version: service.ExportVersion,
			Items: []service.ExportItem{{
				ID:     itemID,
				Image:  &service.ExportImage{Key: "items/u/cover.webp", URL: "/images/items/u/cover.webp"},
				Photos: []service.ExportImage{{ID: itemPhotoID, Key: "items/u/back.PNG"}},
				Fit:    &service.ExportFit{Level: 2, Label: "Fits badly", SetBy: "ai"},
				FitPhotos: []service.ExportFitPhoto{{Pose: "arms_up", Image: service.ExportImage{Key: "items/u/fit/i/x.webp"}}},
			}},
			Outfits: []service.ExportOutfit{{
				ID:     outfitID,
				Photos: []service.ExportImage{{ID: outfitPhotoID, Key: "outfit-photos/o/mirror.jpg"}},
			}},
			Calendar: []service.ExportCalendarDay{
				{Date: "2026-12-14", OutfitID: outfitID, Photo: &service.ExportImage{Key: "days/d.jpg"}},
				{Date: "2026-12-15", OutfitID: outfitID},
			},
		}
	}

	coverFile := "photos/items/" + itemID.String() + "/cover.webp"
	backFile := "photos/items/" + itemID.String() + "/" + itemPhotoID.String() + ".png"
	outfitFile := "photos/outfits/" + outfitID.String() + "/" + outfitPhotoID.String() + ".jpg"
	dayFile := "photos/calendar/2026-12-14.jpg"
	fitFile := "photos/fit/" + itemID.String() + "/arms_up.webp"

	tests := []struct {
		name        string
		missing     string
		wantFiles   []string
		wantMissing []string
	}{
		{
			name:      "writes every photo and the json last",
			wantFiles: []string{coverFile, backFile, fitFile, outfitFile, dayFile, "export.json"},
		},
		{
			name:        "missing photo is listed and the zip still downloads",
			missing:     "items/u/back.PNG",
			wantFiles:   []string{coverFile, fitFile, outfitFile, dayFile, "export.json"},
			wantMissing: []string{backFile},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			images := mocks.NewMockExportImageReader(t)
			images.EXPECT().GetImage(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, key string) ([]byte, string, error) {
				if key == tt.missing {
					return nil, "", service.ErrNotFound
				}
				return []byte("bytes:" + key), "image/jpeg", nil
			})

			var buf bytes.Buffer
			require.NoError(t, service.WriteExportZip(t.Context(), &buf, service.WriteExportZipInput{Export: export(), Images: images}))

			zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			require.NoError(t, err)
			names := make([]string, len(zr.File))
			files := map[string][]byte{}
			for i, f := range zr.File {
				names[i] = f.Name
				rc, err := f.Open()
				require.NoError(t, err)
				files[f.Name], err = io.ReadAll(rc)
				require.NoError(t, err)
				require.NoError(t, rc.Close())
			}
			assert.Equal(t, tt.wantFiles, names)
			assert.Equal(t, "bytes:items/u/cover.webp", string(files[coverFile]))

			var got service.Export
			require.NoError(t, json.Unmarshal(files["export.json"], &got))
			assert.Equal(t, service.ExportVersion, got.Version)
			assert.Equal(t, tt.wantMissing, got.MissingFiles)
			assert.Equal(t, coverFile, got.Items[0].Image.File)
			assert.Equal(t, outfitFile, got.Outfits[0].Photos[0].File)
			assert.Equal(t, dayFile, got.Calendar[0].Photo.File)
			assert.Equal(t, fitFile, got.Items[0].FitPhotos[0].Image.File)
			assert.Equal(t, "Fits badly", got.Items[0].Fit.Label)
			assert.Nil(t, got.Calendar[1].Photo)
			if tt.missing != "" {
				assert.Empty(t, got.Items[0].Photos[0].File)
			} else {
				assert.Equal(t, backFile, got.Items[0].Photos[0].File)
			}
		})
	}
}
