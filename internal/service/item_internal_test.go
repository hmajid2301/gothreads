package service

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service/mocks"
)

var testPNGInternal = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x10, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x62, 0xfa, 0xcf, 0xc0, 0x00,
	0x08, 0x00, 0x00, 0xff, 0xff, 0x03, 0x09, 0x01, 0x02, 0x58, 0xb6, 0xd5,
	0x50, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60,
	0x82,
}

func Test_extensionFromContentType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ct   string
		want string
	}{
		{name: "jpeg", ct: "image/jpeg", want: ".jpg"},
		{name: "png", ct: "image/png", want: ".png"},
		{name: "webp", ct: "image/webp", want: ".webp"},
		{name: "unknown defaults to bin", ct: "application/octet-stream", want: ".bin"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, extensionFromContentType(tt.ct))
		})
	}
}

func Test_firstNonEmpty(t *testing.T) {
	t.Parallel()

	t.Run("should return first non-empty value", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a", firstNonEmpty("a", "b"))
	})

	t.Run("should skip empty values", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "b", firstNonEmpty("", "b"))
	})

	t.Run("should return empty when all values empty", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "", firstNonEmpty("", ""))
	})
}

func Test_uploadCleanImage(t *testing.T) {
	t.Parallel()

	t.Run("should delete raw key when clean key differs", func(t *testing.T) {
		t.Parallel()

		logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
		store := mocks.NewMockItemStore(t)
		uploader := mocks.NewMockUploader(t)
		rembg := mocks.NewMockBgRemover(t)
		analyzer := mocks.NewMockImageDescriber(t)
		matcher := mocks.NewMockStyleMatcher(t)
		svc := NewItemService(logger, store, uploader, rembg, analyzer, matcher)

		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		rawKey := "items/user/original.jpg"
		cleanPNG := []byte{0x89, 0x50, 0x4e, 0x47}

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).Return(cleanPNG, nil)

		uploader.On("UploadImage", mock.Anything, userID, cleanPNG, mock.MatchedBy(func(key string) bool {
			return key == "items/"+userID.String()+"/"+itemID.String()+".png"
		}), "image/png").Return(nil)

		uploader.On("DeleteImage", mock.Anything, rawKey).Return(nil)

		result := svc.uploadCleanImage(context.Background(), userID, testPNGInternal, rawKey, itemID)

		assert.Contains(t, result, itemID.String())
		assert.Contains(t, result, ".png")
		assert.NotEqual(t, rawKey, result)
	})
}
