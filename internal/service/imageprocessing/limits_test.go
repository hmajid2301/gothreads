package imageprocessing_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service/imageprocessing"
)

func TestUnitCheckDimensions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{name: "small image passes", data: encodePNG(t, createTestImage(10, 10))},
		{name: "exactly at the limit passes", data: gothreadstest.PNGHeader(5000, 4000)},
		{name: "one row over the limit fails", data: gothreadstest.PNGHeader(5000, 4001), wantErr: imageprocessing.ErrTooManyPixels},
		{name: "huge header fails without decoding", data: gothreadstest.PNGHeader(30000, 30000), wantErr: imageprocessing.ErrTooManyPixels},
		{name: "maximum png dimensions fail", data: gothreadstest.PNGHeader(1<<16, 1<<16), wantErr: imageprocessing.ErrTooManyPixels},
		{name: "garbage is unreadable", data: []byte("not an image"), wantErr: imageprocessing.ErrUnreadable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := imageprocessing.CheckDimensions(tt.data, imageprocessing.MaxUploadPixels)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
