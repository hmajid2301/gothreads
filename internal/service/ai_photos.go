package service

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

const (
	maxAIPhotos     = 6
	maxAIPhotoBytes = 4 << 20
)

func optionalJobPhotoContext(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline := time.Now().Add(10 * time.Second)
	if parent, ok := ctx.Deadline(); ok && parent.Add(-2*time.Second).Before(deadline) {
		deadline = parent.Add(-2 * time.Second)
	}
	return context.WithDeadline(ctx, deadline)
}

type aiImageReader interface {
	GetImage(context.Context, string) ([]byte, string, error)
}

type storedAIPhoto struct {
	Reader     aiImageReader
	Key, Label string
}

type aiPhotoBatch struct {
	photos []ai.RatingPhoto
	seen   map[string]bool
	bytes  int
	limit  int
}

func (b *aiPhotoBatch) full() bool {
	return len(b.photos) >= cmp.Or(b.limit, maxAIPhotos)
}

func itemCoverKey(item Item, owner uuid.UUID) string {
	if owner == uuid.Nil || item.UserID != owner {
		return ""
	}
	if key := aiPhotoKey(item.ImageURL, fmt.Sprintf("items/%s/", owner)); key != "" {
		return key
	}
	return aiPhotoKey(item.ImageURL, fmt.Sprintf("items/%s/photos/%s/", owner, item.ID))
}

func aiPhotoKey(url, prefix string) string {
	key, ok := strings.CutPrefix(url, imageProxyURL(""))
	if !ok || path.Clean(key) != key {
		return ""
	}
	name, ok := strings.CutPrefix(key, prefix)
	if !ok || name == "" || strings.ContainsAny(name, "/\\%?#") {
		return ""
	}
	return key
}

func (b *aiPhotoBatch) appendImage(ctx context.Context, in storedAIPhoto) bool {
	if in.Key == "" || in.Reader == nil || b.seen[in.Key] || b.full() || ctx.Err() != nil {
		return false
	}
	if b.seen == nil {
		b.seen = make(map[string]bool)
	}
	b.seen[in.Key] = true
	data, _, err := in.Reader.GetImage(ctx, in.Key)
	return err == nil && b.appendData(data, in.Label)
}

func (b *aiPhotoBatch) appendData(data []byte, label string) bool {
	if b.full() || len(data) > 15<<20 {
		return false
	}
	resized, err := imageprocessing.RatingImage(data)
	if err != nil {
		return false
	}
	size := base64.StdEncoding.EncodedLen(len(resized.Data))
	if b.bytes+size > maxAIPhotoBytes {
		return false
	}
	b.bytes += size
	b.photos = append(b.photos, ai.RatingPhoto{Label: label, ContentType: resized.ContentType, Base64: base64.StdEncoding.EncodeToString(resized.Data)})
	return true
}
