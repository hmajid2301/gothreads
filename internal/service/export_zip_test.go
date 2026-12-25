package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	entryA := uuid.Must(uuid.NewV7())
	entryB := uuid.Must(uuid.NewV7())
	guideID := uuid.Must(uuid.NewV7())
	repairID := uuid.Must(uuid.NewV7())
	repairPhotoID := uuid.Must(uuid.NewV7())
	wantID := uuid.Must(uuid.NewV7())
	wantPhotoID := uuid.Must(uuid.NewV7())
	linkID := uuid.Must(uuid.NewV7())

	export := func() service.Export {
		return service.Export{
			Version: service.ExportVersion,
			Items: []service.ExportItem{{
				ID:        itemID,
				Image:     &service.ExportImage{Key: "items/u/cover.webp", URL: "/images/items/u/cover.webp"},
				Photos:    []service.ExportImage{{ID: itemPhotoID, Key: "items/u/back.PNG"}},
				Fit:       &service.ExportFit{Level: 2, Label: "Fits badly", SetBy: "ai"},
				FitPhotos: []service.ExportFitPhoto{{Pose: "arms_up", Image: service.ExportImage{Key: "items/u/fit/i/x.webp"}}},
			}},
			Outfits: []service.ExportOutfit{{
				ID:     outfitID,
				Photos: []service.ExportImage{{ID: outfitPhotoID, Key: "outfit-photos/o/mirror.jpg"}},
			}},
			Calendar: []service.ExportCalendarDay{
				{ID: entryA, Date: "2026-12-14", OutfitID: outfitID, Photo: &service.ExportImage{Key: "days/d.jpg"}},
				{ID: entryB, Date: "2026-12-14", OutfitID: outfitID, Photo: &service.ExportImage{Key: "days/e.jpg"}},
				{Date: "2026-12-15", OutfitID: outfitID},
			},
			Fit: service.ExportFitData{Guides: []service.ExportFitGuide{{ID: guideID, Kind: "photo", Image: &service.ExportImage{Key: "items/u/fit-guides/g.png"}}}},
			Repairs: []service.ExportRepair{{ID: repairID, Photos: []service.ExportRepairPhoto{
				{Stage: "before", Image: service.ExportImage{ID: repairPhotoID, Key: "items/u/repairs/r/p.jpg"}},
			}}},
			Wishlist: []service.ExportWant{{
				ID:     wantID,
				Photos: []service.ExportWantPhoto{{Image: service.ExportImage{ID: wantPhotoID, ContentType: "image/webp", Data: []byte("want")}}},
				Links:  []service.ExportWantLink{{ID: linkID, PreviewImage: &service.ExportImage{ContentType: "image/png", Data: []byte("link")}}, {ID: uuid.Must(uuid.NewV7())}},
			}},
		}
	}

	coverFile := "photos/items/" + itemID.String() + "/cover.webp"
	backFile := "photos/items/" + itemID.String() + "/" + itemPhotoID.String() + ".png"
	outfitFile := "photos/outfits/" + outfitID.String() + "/" + outfitPhotoID.String() + ".jpg"
	dayFile := "photos/calendar/" + entryA.String() + ".jpg"
	sameDayFile := "photos/calendar/" + entryB.String() + ".jpg"
	fitFile := "photos/fit/" + itemID.String() + "/arms_up.webp"
	guideFile := "photos/fit-guides/" + guideID.String() + ".png"
	repairFile := "photos/repairs/" + repairID.String() + "/" + repairPhotoID.String() + ".jpg"
	wantFile := "photos/wishlist/" + wantID.String() + "/" + wantPhotoID.String() + ".webp"
	linkFile := "photos/wishlist/links/" + linkID.String() + "/preview.png"
	rest := []string{guideFile, repairFile, wantFile, linkFile, "export.json"}

	tests := []struct {
		name        string
		missing     string
		wantFiles   []string
		wantMissing []string
	}{
		{
			name:      "writes every photo and the json last",
			wantFiles: append([]string{coverFile, backFile, fitFile, outfitFile, dayFile, sameDayFile}, rest...),
		},
		{
			name:        "missing photo is listed and the zip still downloads",
			missing:     "items/u/back.PNG",
			wantFiles:   append([]string{coverFile, fitFile, outfitFile, dayFile, sameDayFile}, rest...),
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
			assert.Equal(t, sameDayFile, got.Calendar[1].Photo.File)
			assert.Nil(t, got.Calendar[2].Photo)
			assert.Equal(t, guideFile, got.Fit.Guides[0].Image.File)
			assert.Equal(t, repairFile, got.Repairs[0].Photos[0].Image.File)
			assert.Equal(t, wantFile, got.Wishlist[0].Photos[0].Image.File)
			assert.Equal(t, linkFile, got.Wishlist[0].Links[0].PreviewImage.File)
			assert.Nil(t, got.Wishlist[0].Links[1].PreviewImage)
			assert.Equal(t, "want", string(files[wantFile]))
			if tt.missing != "" {
				assert.Empty(t, got.Items[0].Photos[0].File)
			} else {
				assert.Equal(t, backFile, got.Items[0].Photos[0].File)
			}
		})
	}
}

func TestUnitWriteExportZip_ReadErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		strict  bool
		readErr error
		wantErr bool
	}{
		{name: "export lists any unreadable photo as missing", readErr: assert.AnError},
		{name: "strict lists a missing photo", strict: true, readErr: service.ErrNotFound},
		{name: "strict fails on any other read error", strict: true, readErr: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			itemID := uuid.Must(uuid.NewV7())
			images := mocks.NewMockExportImageReader(t)
			images.EXPECT().GetImage(mock.Anything, "items/u/cover.jpg").Return(nil, "", fmt.Errorf("failed to get object: %w", tt.readErr))
			export := service.Export{Version: service.ExportVersion, Items: []service.ExportItem{{ID: itemID, Image: &service.ExportImage{Key: "items/u/cover.jpg"}}}}

			var buf bytes.Buffer
			err := service.WriteExportZip(t.Context(), &buf, service.WriteExportZipInput{Export: export, Images: images, Strict: tt.strict})

			if tt.wantErr {
				require.ErrorIs(t, err, tt.readErr)
				return
			}
			require.NoError(t, err)
			zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			require.NoError(t, err)
			rc, err := zr.Open("export.json")
			require.NoError(t, err)
			var got service.Export
			require.NoError(t, json.NewDecoder(rc).Decode(&got))
			assert.Equal(t, []string{fmt.Sprintf("photos/items/%s/cover.jpg", itemID)}, got.MissingFiles)
		})
	}
}
