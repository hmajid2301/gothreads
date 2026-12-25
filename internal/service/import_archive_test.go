package service_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitDecodeExport_Versions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		file   string
		check  func(t *testing.T, e service.Export)
		notIn  int
		errors int
	}{
		{
			file: "v1.json",
			check: func(t *testing.T, e service.Export) {
				require.Len(t, e.Items, 2)
				assert.Equal(t, &service.ExportSize{System: "other", Value: "M"}, e.Items[0].Size, "a v1 size string becomes an other size")
				assert.Equal(t, []service.Material{{Name: "Cotton"}}, e.Items[0].Materials)
				assert.Nil(t, e.Items[1].Size)
				assert.Equal(t, "2025-02-01", e.Items[1].LeftOn, "archived items get a left-on date")
				assert.Equal(t, []string{"work"}, e.Outfits[0].Tags, "the v1 occasion becomes a tag")
				assert.Equal(t, []service.ExportOutfitItem{{ItemID: e.Items[1].ID, Position: 0}, {ItemID: e.Items[0].ID, Position: 1}}, e.Outfits[0].Items)
				assert.NotEqual(t, uuid.Nil, e.Calendar[0].ID, "entries without ids get one")
				assert.NotEqual(t, uuid.Nil, e.WearHistory[0].ID)
				assert.Empty(t, e.Repairs)
				assert.Empty(t, e.Fit.Guides)
			},
			notIn: 15,
		},
		{
			file: "v2.json",
			check: func(t *testing.T, e service.Export) {
				assert.Equal(t, &service.ExportSize{System: "other", Value: "UK 40"}, e.Items[0].Size)
				assert.Equal(t, map[string]int{"Outerwear": 20}, e.Settings.CategoryLaundryThresholds)
				assert.Equal(t, "photos/calendar/2025-01-05.jpg", e.Calendar[0].Photo.File, "v2 calendar photos are keyed by date")
				assert.Empty(t, e.Sizes.Measurements)
			},
			notIn: 12,
		},
		{
			file: "v3.json",
			check: func(t *testing.T, e service.Export) {
				assert.Equal(t, &service.ExportSize{System: "uk", Value: "40", Fit: "true"}, e.Items[0].Size)
				assert.Equal(t, "imperial", e.Sizes.Units)
				assert.Len(t, e.Occasions, 1)
				assert.Empty(t, e.Trips)
				assert.Empty(t, e.Collections)
			},
			notIn: 9,
		},
		{
			file: "v4.json",
			check: func(t *testing.T, e service.Export) {
				assert.Len(t, e.Items, 3)
				assert.Len(t, e.Repairs, 1)
				assert.Len(t, e.Trips[0].Looks, 1)
				assert.Len(t, e.Fit.Events, 1)
				assert.NotEmpty(t, e.Outfits[0].AIRating)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			data := readFixture(t, tt.file)

			got, err := service.DecodeExport(data)

			require.NoError(t, err)
			tt.check(t, got)
			assert.Len(t, service.ImportNotInExport(got.Version), tt.notIn)
			errs, _ := service.ValidateExport(&got, nil)
			assert.Empty(t, errs, "fixture %s is valid", tt.file)
		})
	}
}

func TestUnitDecodeExport_Rejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    string
		wantErr string
	}{
		{name: "not json", data: "nope", wantErr: "isn't valid JSON"},
		{name: "future version", data: `{"version": 5}`, wantErr: "version 5"},
		{name: "missing version", data: `{}`, wantErr: "version 0"},
		{name: "wrong shape", data: `{"version": 4, "items": {"a": 1}}`, wantErr: "doesn't match"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := service.DecodeExport([]byte(tt.data))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestUnitOpenImportArchive(t *testing.T) {
	t.Parallel()

	v4 := readFixture(t, "v4.json")
	png := pngBytes()
	valid := map[string][]byte{
		"export.json": v4,
		"photos/items/01890000-0000-7000-8000-000000000001/cover.jpg":                                   png,
		"photos/calendar/01890000-0000-7000-8000-000000000020.jpg":                                      png,
		"photos/repairs/01890000-0000-7000-8000-000000000060/01890000-0000-7000-8000-000000000061.jpg":  png,
		"photos/wishlist/01890000-0000-7000-8000-000000000080/01890000-0000-7000-8000-000000000082.png": png,
	}
	with := func(extra map[string][]byte) map[string][]byte {
		out := map[string][]byte{}
		for k, v := range valid {
			out[k] = v
		}
		for k, v := range extra {
			if v == nil {
				delete(out, k)
				continue
			}
			out[k] = v
		}
		return out
	}

	tests := []struct {
		name         string
		data         []byte
		wantProblem  string
		wantWarning  string
		wantPhotos   int
		wantNoErrors bool
	}{
		{name: "valid v4 zip", data: zipOf(t, valid), wantPhotos: 4, wantNoErrors: true},
		{name: "bare v1 json", data: readFixture(t, "v1.json"), wantNoErrors: true},
		{name: "not a zip", data: []byte("PK nope"), wantProblem: "isn't a gothreads export ZIP"},
		{name: "no export.json", data: zipOf(t, map[string][]byte{"other.txt": []byte("x")}), wantProblem: "no export.json"},
		{name: "path traversal", data: zipOf(t, with(map[string][]byte{"../evil.sh": []byte("x")})), wantProblem: "Unsafe file name"},
		{name: "absolute path", data: zipOf(t, with(map[string][]byte{"/etc/passwd": []byte("x")})), wantProblem: "Unsafe file name"},
		{name: "backslash", data: zipOf(t, with(map[string][]byte{`photos\x.jpg`: []byte("x")})), wantProblem: "Unsafe file name"},
		{name: "unknown entry", data: zipOf(t, with(map[string][]byte{"photos/extra.jpg": png})), wantProblem: "Unexpected file"},
		{name: "too many entries", data: manyEntriesZip(t), wantProblem: "entries; the limit is"},
		{name: "zip bomb", data: bombZip(t), wantProblem: "larger than 2 GiB"},
		{name: "export.json over 64 MiB", data: bigJSONZip(t), wantProblem: "export.json is larger than 64 MiB"},
		{name: "missing photo is a warning", data: zipOf(t, with(map[string][]byte{"photos/calendar/01890000-0000-7000-8000-000000000020.jpg": nil})), wantWarning: "isn't in the ZIP", wantPhotos: 3, wantNoErrors: true},
		{name: "photo that isn't an image is a warning", data: zipOf(t, with(map[string][]byte{"photos/calendar/01890000-0000-7000-8000-000000000020.jpg": []byte("not an image")})), wantWarning: "isn't a usable image", wantPhotos: 4, wantNoErrors: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			summary, err := service.InspectImport(bytes.NewReader(tt.data), int64(len(tt.data)))

			require.NoError(t, err)
			if tt.wantProblem != "" {
				require.NotEmpty(t, summary.Errors)
				assert.Contains(t, strings.Join(summary.Errors, "\n"), tt.wantProblem)
				return
			}
			if tt.wantNoErrors {
				assert.Empty(t, summary.Errors)
			}
			if tt.wantWarning != "" {
				assert.Contains(t, strings.Join(summary.Warnings, "\n"), tt.wantWarning)
			}
			assert.Equal(t, tt.wantPhotos, summary.Counts.Photos)
		})
	}
}

func TestUnitInspectImport_Summary(t *testing.T) {
	t.Parallel()

	data := zipOf(t, map[string][]byte{"export.json": readFixture(t, "v3.json")})

	summary, err := service.InspectImport(bytes.NewReader(data), int64(len(data)))

	require.NoError(t, err)
	assert.Equal(t, 3, summary.Version)
	assert.Equal(t, service.ImportCounts{Items: 1, Outfits: 1, Wears: 1, CalendarEntries: 1}, summary.Counts)
	assert.Contains(t, summary.NotInExport, "Repairs")
	assert.Contains(t, strings.Join(summary.Warnings, "\n"), "photos/fit/", "a listed fit photo that's missing from the ZIP")
}

func TestUnitInspectImport_CapsErrors(t *testing.T) {
	t.Parallel()

	var export service.Export
	require.NoError(t, json.Unmarshal(readFixture(t, "v4.json"), &export))
	for i := range 60 {
		export.Items = append(export.Items, service.ExportItem{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Bad %d", i), ColorSwatch: "Teal", Category: "Tops"})
	}
	data, err := json.Marshal(export)
	require.NoError(t, err)

	summary, err := service.InspectImport(bytes.NewReader(data), int64(len(data)))

	require.NoError(t, err)
	assert.Len(t, summary.Errors, service.ImportMaxListedProblems)
	assert.Equal(t, 10, summary.MoreErrors)
}

func TestUnitOpenImportArchive_BareJSONTooLarge(t *testing.T) {
	t.Parallel()

	_, problems, err := service.OpenImportArchive(bareJSONReader{}, 65<<20)

	require.NoError(t, err)
	assert.Equal(t, []string{"export.json is larger than 64 MiB."}, problems)
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", "export", name))
	require.NoError(t, err)
	return data
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		_, err = f.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func manyEntriesZip(t *testing.T) []byte {
	t.Helper()

	files := map[string][]byte{}
	for i := range service.ImportMaxEntries + 1 {
		files[fmt.Sprintf("f%d", i)] = nil
	}
	return zipOf(t, files)
}

func bombZip(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.CreateRaw(&zip.FileHeader{Name: "export.json", Method: zip.Deflate, CompressedSize64: 2, UncompressedSize64: 3 << 30, CRC32: 0})
	require.NoError(t, err)
	_, err = f.Write([]byte{0x03, 0x00})
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func bigJSONZip(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.CreateHeader(&zip.FileHeader{Name: "export.json", Method: zip.Deflate})
	require.NoError(t, err)
	_, err = f.Write([]byte(`{"version": 4, "items": [`))
	require.NoError(t, err)
	_, err = f.Write(bytes.Repeat([]byte(" "), 64<<20))
	require.NoError(t, err)
	_, err = f.Write([]byte(`]}`))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

type bareJSONReader struct{}

func (bareJSONReader) ReadAt(p []byte, off int64) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	if off == 0 && len(p) > 0 {
		p[0] = '{'
	}
	return len(p), nil
}

func pngBytes() []byte {
	return []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")
}
