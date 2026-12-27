package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"golang.org/x/crypto/bcrypt"

	"gothreads/internal/identity"
)

var (
	ErrShareLinkNotFound   = errors.New("share link not found")
	ErrShareOutfitNotFound = errors.New("share outfit not found")
)

const (
	MinSharePasswordLength = 4
	MaxSharePasswordLength = 72
)

type ShareExpiry string

const (
	ShareExpiry7Days  ShareExpiry = "7d"
	ShareExpiry30Days ShareExpiry = "30d"
	ShareExpiryNever  ShareExpiry = "never"
)

type ShareLink struct {
	ID             uuid.UUID
	Token          string
	Label          string
	ExpiresAt      *time.Time
	CreatedAt      time.Time
	OutfitID       *uuid.UUID
	OutfitName     string
	CollectionID   *uuid.UUID
	CollectionName string
	HasPassword    bool
	ShowSizes      bool
	Collage        []Item
}

func (l ShareLink) Title() string {
	if l.Label != "" {
		return l.Label
	}
	if l.OutfitName != "" {
		return l.OutfitName
	}
	if l.CollectionName != "" {
		return l.CollectionName
	}
	return "Deleted outfit"
}

func (l ShareLink) Kind() string {
	if l.CollectionID != nil {
		return "Collection"
	}
	return "Outfit"
}

func (l ShareLink) Expired(now time.Time) bool {
	return l.ExpiresAt != nil && !now.Before(*l.ExpiresAt)
}

type CreateShareLinkParams struct {
	UserID       uuid.UUID
	Token        string
	Label        string
	ExpiresAt    *time.Time
	OutfitID     *uuid.UUID
	CollectionID *uuid.UUID
	PasswordHash []byte
	ShowSizes    bool
}

type CreateShareLinkInput struct {
	UserID       uuid.UUID
	Label        string
	Expiry       ShareExpiry
	OutfitID     uuid.UUID
	CollectionID uuid.UUID
	Password     string
	ShowSizes    bool
}

type ShareStore interface {
	CreateShareLink(ctx context.Context, params CreateShareLinkParams) (ShareLink, error)
	ListShareLinks(ctx context.Context) ([]ShareLink, error)
	ListShareLinksForOutfit(ctx context.Context, outfitID uuid.UUID) ([]ShareLink, error)
	DeleteShareLink(ctx context.Context, id uuid.UUID) error
	GetShareOwner(ctx context.Context) (ShareOwner, error)
}

type ShareOwner struct {
	ID           uuid.UUID
	Name         string
	OutfitID     *uuid.UUID
	CollectionID *uuid.UUID
	PasswordHash []byte
	ShowSizes    bool
}

func (o ShareOwner) PasswordProtected() bool { return len(o.PasswordHash) > 0 }

func (o ShareOwner) CheckPassword(password string) bool {
	return o.PasswordProtected() && bcrypt.CompareHashAndPassword(o.PasswordHash, []byte(password)) == nil
}

// UnlockProof binds the unlock cookie to this token and password hash, so it
// cannot be forged without the hash and dies when the link is revoked.
func (o ShareOwner) UnlockProof(token string) string {
	mac := hmac.New(sha256.New, o.PasswordHash)
	mac.Write([]byte(token))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (o ShareOwner) ValidUnlockProof(token, proof string) bool {
	return o.PasswordProtected() && hmac.Equal([]byte(o.UnlockProof(token)), []byte(proof))
}

type ShareService struct {
	store   ShareStore
	logger  *slog.Logger
	ogCards OGCardPurger
}

func NewShareService(store ShareStore) *ShareService {
	return &ShareService{store: store, logger: slog.Default()}
}

func (s *ShareService) WithOGCards(purger OGCardPurger, logger *slog.Logger) *ShareService {
	s.ogCards = purger
	s.logger = logger
	return s
}

func (s *ShareService) ListShareLinksForOutfit(ctx context.Context, outfitID uuid.UUID) ([]ShareLink, error) {
	links, err := s.store.ListShareLinksForOutfit(ctx, outfitID)
	if err != nil {
		return nil, fmt.Errorf("failed to list share links for outfit: %w", err)
	}
	return links, nil
}

func (s *ShareService) CreateShareLink(ctx context.Context, input CreateShareLinkInput) (ShareLink, error) {
	if (input.OutfitID == uuid.Nil) == (input.CollectionID == uuid.Nil) {
		return ShareLink{}, ErrShareOutfitNotFound
	}
	expiresAt, err := s.expiresAt(input.Expiry)
	if err != nil {
		return ShareLink{}, err
	}

	var passwordHash []byte
	if input.Password != "" {
		passwordHash, err = bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			return ShareLink{}, fmt.Errorf("failed to hash share password: %w", err)
		}
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ShareLink{}, fmt.Errorf("failed to generate share token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	link, err := s.store.CreateShareLink(ctx, CreateShareLinkParams{
		UserID:       input.UserID,
		Token:        token,
		Label:        input.Label,
		ExpiresAt:    expiresAt,
		OutfitID:     optionalUUID(input.OutfitID),
		CollectionID: optionalUUID(input.CollectionID),
		PasswordHash: passwordHash,
		ShowSizes:    input.ShowSizes,
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if input.CollectionID != uuid.Nil {
				return ShareLink{}, ErrCollectionNotFound
			}
			return ShareLink{}, ErrShareOutfitNotFound
		}
		return ShareLink{}, fmt.Errorf("failed to create share link: %w", err)
	}
	return link, nil
}

func (s *ShareService) ListShareLinks(ctx context.Context) ([]ShareLink, error) {
	links, err := s.store.ListShareLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list share links: %w", err)
	}
	return links, nil
}

func (s *ShareService) RevokeShareLink(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteShareLink(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrShareLinkNotFound
		}
		return fmt.Errorf("failed to revoke share link: %w", err)
	}
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return nil
}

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

func optionalUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
