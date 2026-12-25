package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
)

const (
	ImportMaxEntries      = 20_000
	ImportMaxUncompressed = 2 << 30
	importMaxImageBytes   = 15 << 20
	importMaxJSONBytes    = 64 << 20
)

var importJSONTooLargeMsg = fmt.Sprintf("export.json is larger than %d MiB.", importMaxJSONBytes>>20)

var (
	ErrImportTooLarge = errors.New("import is larger than the limit")
	errImportBadImage = errors.New("image is not a JPG, PNG, WebP or AVIF")
)

type ImportArchive struct {
	Export Export
	files  map[string]*zip.File
	budget *importBudget
}

type importBudget struct {
	left int64
}

type countingReader struct {
	r      io.Reader
	budget *importBudget
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.budget.left -= int64(n)
	if c.budget.left < 0 {
		return n, ErrImportTooLarge
	}
	return n, err
}

// Problems with the file itself are returned as validation errors so the
// summary can show them; err is only set when the reader itself fails.
func OpenImportArchive(r io.ReaderAt, size int64) (*ImportArchive, []string, error) {
	head := make([]byte, min(size, 64))
	if _, err := r.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("failed to read import file: %w", err)
	}
	if trimmed := bytes.TrimLeft(head, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '{' {
		if size > importMaxJSONBytes {
			return nil, []string{importJSONTooLargeMsg}, nil
		}
		archive := &ImportArchive{files: map[string]*zip.File{}, budget: &importBudget{left: ImportMaxUncompressed}}
		if problems := archive.decode(io.NewSectionReader(r, 0, size)); len(problems) > 0 {
			return nil, problems, nil
		}
		return archive, nil, nil
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, []string{"The file isn't a gothreads export ZIP."}, nil
	}
	if len(zr.File) > ImportMaxEntries {
		return nil, []string{fmt.Sprintf("The ZIP has %d entries; the limit is %d.", len(zr.File), ImportMaxEntries)}, nil
	}

	archive := &ImportArchive{files: make(map[string]*zip.File, len(zr.File)), budget: &importBudget{left: ImportMaxUncompressed}}
	var problems []string
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
		if !cleanEntryName(f.Name) {
			problems = append(problems, fmt.Sprintf("Unsafe file name in the ZIP: %q.", f.Name))
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		archive.files[f.Name] = f
	}
	if total > ImportMaxUncompressed {
		problems = append(problems, "The ZIP is larger than 2 GiB once unpacked.")
	}
	if len(problems) > 0 {
		return nil, problems, nil
	}

	jsonFile, ok := archive.files[exportJSONName]
	if !ok {
		return nil, []string{"The ZIP has no export.json."}, nil
	}
	if jsonFile.UncompressedSize64 > importMaxJSONBytes {
		return nil, []string{importJSONTooLargeMsg}, nil
	}
	rc, err := jsonFile.Open()
	if err != nil {
		return nil, []string{"export.json can't be read."}, nil
	}
	defer func() { _ = rc.Close() }()
	if problems := archive.decode(rc); len(problems) > 0 {
		return nil, problems, nil
	}

	referenced := archive.referencedFiles()
	for name := range archive.files {
		if name != exportJSONName && !referenced[name] {
			problems = append(problems, fmt.Sprintf("Unexpected file in the ZIP: %q.", name))
		}
	}
	if len(problems) > 0 {
		return nil, problems, nil
	}
	return archive, nil, nil
}

func cleanEntryName(name string) bool {
	if name == "" || strings.Contains(name, `\`) || strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) {
		return false
	}
	trimmed := strings.TrimSuffix(name, "/")
	if path.Clean(trimmed) != trimmed {
		return false
	}
	for _, part := range strings.Split(trimmed, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return true
}

func (a *ImportArchive) decode(r io.Reader) []string {
	data, err := io.ReadAll(io.LimitReader(&countingReader{r: r, budget: a.budget}, importMaxJSONBytes+1))
	if err != nil {
		if errors.Is(err, ErrImportTooLarge) {
			return []string{"The ZIP is larger than 2 GiB once unpacked."}
		}
		return []string{"export.json can't be read."}
	}
	if len(data) > importMaxJSONBytes {
		return []string{importJSONTooLargeMsg}
	}
	export, err := DecodeExport(data)
	if err != nil {
		return []string{err.Error()}
	}
	a.Export = export
	return nil
}

func (a *ImportArchive) Has(file string) bool {
	_, ok := a.files[file]
	return ok
}

func (a *ImportArchive) CheckImage(file string) error {
	f, ok := a.files[file]
	if !ok {
		return ErrNotFound
	}
	if f.UncompressedSize64 > importMaxImageBytes {
		return ErrImportTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("failed to open %s: %w", file, err)
	}
	defer func() { _ = rc.Close() }()
	head, err := io.ReadAll(io.LimitReader(rc, 512))
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", file, err)
	}
	if imageprocessing.IsAVIF(head) {
		return nil
	}
	switch imageprocessing.DetectMedia(head).ContentType {
	case "image/jpeg", "image/png", "image/webp":
		return nil
	default:
		return errImportBadImage
	}
}

func (a *ImportArchive) ReadImage(file string) ([]byte, imageprocessing.Media, error) {
	f, ok := a.files[file]
	if !ok {
		return nil, imageprocessing.Media{}, ErrNotFound
	}
	if f.UncompressedSize64 > importMaxImageBytes {
		return nil, imageprocessing.Media{}, ErrImportTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, imageprocessing.Media{}, fmt.Errorf("failed to open %s: %w", file, err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(&countingReader{r: rc, budget: a.budget}, importMaxImageBytes+1))
	if err != nil {
		return nil, imageprocessing.Media{}, fmt.Errorf("failed to read %s: %w", file, err)
	}
	if len(data) > importMaxImageBytes {
		return nil, imageprocessing.Media{}, ErrImportTooLarge
	}
	if imageprocessing.IsAVIF(data) {
		if data, err = imageprocessing.NormalizeUpload(data); err != nil {
			return nil, imageprocessing.Media{}, fmt.Errorf("failed to convert %s: %w", file, errImportBadImage)
		}
	}
	media := imageprocessing.DetectMedia(data)
	switch media.ContentType {
	case "image/jpeg", "image/png", "image/webp":
		return data, media, nil
	default:
		return nil, media, errImportBadImage
	}
}

func (a *ImportArchive) referencedFiles() map[string]bool {
	refs := map[string]bool{}
	forEachExportImage(&a.Export, func(img *ExportImage) {
		if img.File != "" {
			refs[img.File] = true
		}
	})
	return refs
}

func forEachExportImage(e *Export, fn func(*ExportImage)) {
	visit := func(img *ExportImage) {
		if img != nil {
			fn(img)
		}
	}
	for i := range e.Items {
		visit(e.Items[i].Image)
		for j := range e.Items[i].Photos {
			visit(&e.Items[i].Photos[j])
		}
		for j := range e.Items[i].FitPhotos {
			visit(&e.Items[i].FitPhotos[j].Image)
		}
	}
	for i := range e.Outfits {
		for j := range e.Outfits[i].Photos {
			visit(&e.Outfits[i].Photos[j])
		}
	}
	for i := range e.Calendar {
		visit(e.Calendar[i].Photo)
	}
	for i := range e.Repairs {
		for j := range e.Repairs[i].Photos {
			visit(&e.Repairs[i].Photos[j].Image)
		}
	}
	for i := range e.Fit.Guides {
		visit(e.Fit.Guides[i].Image)
	}
	for i := range e.Wishlist {
		for j := range e.Wishlist[i].Photos {
			visit(&e.Wishlist[i].Photos[j].Image)
		}
		for j := range e.Wishlist[i].Links {
			visit(e.Wishlist[i].Links[j].PreviewImage)
		}
	}
}

func DecodeExport(data []byte) (Export, error) {
	var compat struct {
		Version json.RawMessage `json:"version"`
	}
	if err := json.Unmarshal(data, &compat); err != nil {
		return Export{}, errors.New("export.json isn't valid JSON")
	}
	var version int
	if len(compat.Version) > 0 && json.Unmarshal(compat.Version, &version) != nil {
		return Export{}, errors.New("export.json has no version number")
	}
	if version < 1 || version > ExportVersion {
		return Export{}, fmt.Errorf("export.json has version %d; this app reads versions 1 to %d", version, ExportVersion)
	}

	if version < 3 {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			return Export{}, errors.New("export.json isn't valid JSON")
		}
		if err := upgradeLegacyItems(raw); err != nil {
			return Export{}, err
		}
		upgraded, err := json.Marshal(raw)
		if err != nil {
			return Export{}, fmt.Errorf("failed to re-encode export.json: %w", err)
		}
		data = upgraded
	}

	var export Export
	if err := json.Unmarshal(data, &export); err != nil {
		return Export{}, fmt.Errorf("export.json doesn't match the export format: %w", err)
	}
	normalizeDecodedExport(&export)
	return export, nil
}

func upgradeLegacyItems(raw map[string]json.RawMessage) error {
	items, ok := raw["items"]
	if !ok {
		return nil
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(items, &list); err != nil {
		return errors.New("export.json items aren't a list")
	}
	for _, item := range list {
		if size, ok := item["size"]; ok {
			var legacy string
			if json.Unmarshal(size, &legacy) == nil {
				delete(item, "size")
				if strings.TrimSpace(legacy) != "" {
					item["size"], _ = json.Marshal(ExportSize{System: string(SizeOther), Value: strings.TrimSpace(legacy)})
				}
			}
		}
		if material, ok := item["material"]; ok {
			var legacy string
			if json.Unmarshal(material, &legacy) == nil && strings.TrimSpace(legacy) != "" {
				if _, has := item["materials"]; !has {
					item["materials"], _ = json.Marshal([]Material{{Name: strings.TrimSpace(legacy)}})
				}
			}
			delete(item, "material")
		}
	}
	upgraded, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("failed to re-encode items: %w", err)
	}
	raw["items"] = upgraded
	return nil
}

func normalizeDecodedExport(e *Export) {
	for i := range e.Outfits {
		o := &e.Outfits[i]
		if len(o.Items) == 0 && len(o.ItemIDs) > 0 {
			for pos, id := range o.ItemIDs {
				o.Items = append(o.Items, ExportOutfitItem{ItemID: id, Position: pos})
			}
		}
		o.ItemIDs = nil
		if tag := strings.ToLower(strings.TrimSpace(o.Occasion)); tag != "" && len(o.Tags) == 0 {
			o.Tags = []string{tag}
		}
		o.Occasion = ""
	}
	for i := range e.Items {
		item := &e.Items[i]
		if item.ArchivedAt != nil && item.LeftOn == "" {
			item.LeftOn = item.ArchivedAt.Format(time.DateOnly)
		}
	}
	for i := range e.Calendar {
		if e.Calendar[i].ID.IsNil() {
			e.Calendar[i].ID = uuid.Must(uuid.NewV7())
		}
	}
	for i := range e.WearHistory {
		if e.WearHistory[i].ID.IsNil() {
			e.WearHistory[i].ID = uuid.Must(uuid.NewV7())
		}
	}
}

func ImportNotInExport(version int) []string {
	var out []string
	if version < 2 {
		out = append(out, "Photos", "Per-category laundry thresholds", "Favourites and seasons")
	}
	if version < 3 {
		out = append(out, "Sizes and measurements", "Fit levels and fit photos", "Occasions")
	}
	if version < 4 {
		out = append(out, "Repairs", "Collections", "Wishlist", "Trips", "Fit guides, rules and checks", "Colour rules",
			"AI outfit ratings", "Item copies, archive reasons and formality", "Outfit item order")
	}
	return out
}
