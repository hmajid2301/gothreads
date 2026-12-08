package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

var ErrShareLinkNotFound = errors.New("share link not found")

// ShareExpiry is how long a new share link stays valid.
type ShareExpiry string

const (
	ShareExpiry7Days  ShareExpiry = "7d"
	ShareExpiry30Days ShareExpiry = "30d"
	ShareExpiryNever  ShareExpiry = "never"
)

// ShareLink is a public, read-only link to a user's wardrobe. The raw token is
// never stored; only its hash is.
type ShareLink struct {
	ID        uuid.UUID
	Label     string
	ExpiresAt *time.Time
	CreatedAt time.Time
}

// Expired reports whether the link has passed its expiry at now.
func (l ShareLink) Expired(now time.Time) bool {
	return l.ExpiresAt != nil && !now.Before(*l.ExpiresAt)
}

type CreateShareLinkParams struct {
	UserID    uuid.UUID
	TokenHash []byte
	Label     string
	ExpiresAt *time.Time
}

type CreateShareLinkInput struct {
	UserID uuid.UUID
	Label  string
	// Expiry defaults to 7 days when empty.
	Expiry ShareExpiry
}

type ShareStore interface {
	CreateShareLink(ctx context.Context, params CreateShareLinkParams) (ShareLink, error)
	ListShareLinks(ctx context.Context) ([]ShareLink, error)
	DeleteShareLink(ctx context.Context, id uuid.UUID) error
	// GetShareOwner returns the owner of the live share link in ctx, or
	// ErrNotFound when it is unknown, expired or revoked.
	GetShareOwner(ctx context.Context) (ShareOwner, error)
}

// ShareOwner is the user whose wardrobe a share link shows.
type ShareOwner struct {
	ID   uuid.UUID
	Name string
}

type ShareService struct {
	store ShareStore
}

func NewShareService(store ShareStore) *ShareService {
	return &ShareService{store: store}
}

// CreateShareLink stores a new link and returns it with its raw token, which
// is only available here.
func (s *ShareService) CreateShareLink(ctx context.Context, input CreateShareLinkInput) (ShareLink, string, error) {
	expiresAt, err := s.expiresAt(input.Expiry)
	if err != nil {
		return ShareLink{}, "", err
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ShareLink{}, "", fmt.Errorf("failed to generate share token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	link, err := s.store.CreateShareLink(ctx, CreateShareLinkParams{
		UserID:    input.UserID,
		TokenHash: HashShareToken(token),
		Label:     input.Label,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return ShareLink{}, "", fmt.Errorf("failed to create share link: %w", err)
	}
	return link, token, nil
}

func (s *ShareService) ListShareLinks(ctx context.Context) ([]ShareLink, error) {
	links, err := s.store.ListShareLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list share links: %w", err)
	}
	return links, nil
}

// RevokeShareLink deletes the link; anyone holding its token loses access.
func (s *ShareService) RevokeShareLink(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteShareLink(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrShareLinkNotFound
		}
		return fmt.Errorf("failed to revoke share link: %w", err)
	}
	return nil
}

// ResolveShare returns the owner of the share link in ctx (set via
// identity.SetShareInContext), or ErrShareLinkNotFound when the link is
// unknown, expired or revoked.
func (s *ShareService) ResolveShare(ctx context.Context) (ShareOwner, error) {
	owner, err := s.store.GetShareOwner(ctx)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ShareOwner{}, ErrShareLinkNotFound
		}
		return ShareOwner{}, fmt.Errorf("failed to resolve share link: %w", err)
	}
	return owner, nil
}

func (s *ShareService) expiresAt(expiry ShareExpiry) (*time.Time, error) {
	var days int
	switch expiry {
	case "", ShareExpiry7Days:
		days = 7
	case ShareExpiry30Days:
		days = 30
	case ShareExpiryNever:
		return nil, nil
	default:
		return nil, fmt.Errorf("failed to parse share expiry %q", expiry)
	}
	t := time.Now().AddDate(0, 0, days)
	return &t, nil
}

// HashShareToken is the stored form of a share token.
func HashShareToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
