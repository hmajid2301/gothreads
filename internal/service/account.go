package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
)

const (
	AccountPurgeStorageJobKind  = "account.purge_storage"
	AccountPurgeKeysJobKind     = "account.purge_keys"
	PurgeKeysBatch              = 1000
	AccountPurgeDelay           = 5 * time.Minute
	AccountDeleteConfirmNoEmail = "DELETE"
)

var ErrConfirmMismatch = errors.New("confirmation does not match")

type AccountStore interface {
	DeleteAccount(ctx context.Context, confirm string) (uuid.UUID, error)
}

type ObjectPurger interface {
	DeletePrefix(ctx context.Context, prefix string) (int, error)
	DeleteKeys(ctx context.Context, keys []string) (int, error)
}

type AccountService struct {
	store  AccountStore
	purger ObjectPurger
}

func NewAccountService(store AccountStore, purger ObjectPurger) *AccountService {
	return &AccountService{store: store, purger: purger}
}

func (s *AccountService) Delete(ctx context.Context, confirm string) (uuid.UUID, error) {
	confirm = strings.TrimSpace(confirm)
	if confirm == "" {
		return uuid.Nil, ErrConfirmMismatch
	}
	userID, err := s.store.DeleteAccount(ctx, confirm)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return uuid.Nil, ErrConfirmMismatch
		}
		return uuid.Nil, fmt.Errorf("failed to delete account: %w", err)
	}
	return userID, nil
}

func (s *AccountService) PurgeStorage(ctx context.Context, userID uuid.UUID) (int, error) {
	if userID == uuid.Nil {
		return 0, fmt.Errorf("failed to purge storage: user ID is empty")
	}
	total := 0
	for _, prefix := range []string{"items", "imports", "backups", "og"} {
		n, err := s.purger.DeletePrefix(ctx, fmt.Sprintf("%s/%s/", prefix, userID))
		total += n
		if err != nil {
			return total, fmt.Errorf("failed to purge %s storage for user %s: %w", prefix, userID, err)
		}
	}
	return total, nil
}

func (s *AccountService) PurgeKeys(ctx context.Context, keys []string) (int, error) {
	all := make([]string, 0, len(keys)*3)
	for _, key := range keys {
		if key == "" {
			continue
		}
		all = append(all, key)
		all = append(all, imageprocessing.ThumbnailKeys(key, imageprocessing.ThumbnailWidth)...)
	}
	n, err := s.purger.DeleteKeys(ctx, all)
	if err != nil {
		return n, fmt.Errorf("failed to purge %d keys: %w", len(keys), err)
	}
	return n, nil
}

func BatchKeys(keys []string) [][]string {
	var batches [][]string
	for start := 0; start < len(keys); start += PurgeKeysBatch {
		batches = append(batches, keys[start:min(start+PurgeKeysBatch, len(keys))])
	}
	return batches
}
