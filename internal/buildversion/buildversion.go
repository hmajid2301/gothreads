package buildversion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"runtime/debug"
)

const (
	Header = "X-Gothreads-Version"
	length = 12
)

func Compute(fsys fs.FS, revision string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", path, err)
		}
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", path, len(data))
		_, _ = h.Write(data)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("failed to hash static files: %w", err)
	}
	_, _ = fmt.Fprintf(h, "revision\x00%s", revision)
	return hex.EncodeToString(h.Sum(nil))[:length], nil
}

// Nix builds have no VCS stamp, so the commit linked in with -ldflags stands in.
func Revision(info *debug.BuildInfo, fallback string) string {
	if info != nil {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				return s.Value
			}
		}
	}
	if fallback == "unknown" {
		return ""
	}
	return fallback
}

type ctxKey struct{}

func WithContext(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, ctxKey{}, version)
}

func FromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKey{}).(string)
	return v
}
