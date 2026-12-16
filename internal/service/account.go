package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	AccountPurgeStorageJobKind  = "account.purge_storage"
	AccountPurgeDelay           = 5 * time.Minute
	AccountDeleteConfirmNoEmail = "DELETE"
)

var ErrConfirmMismatch = errors.New("confirmation does not match")

type AccountStore interface {
	DeleteAccount(ctx context.Context, confirm string) (uuid.UUID, error)
}

type ObjectPurger interface {
	DeletePrefix(ctx context.Context, prefix string) (int, error)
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
	n, err := s.purger.DeletePrefix(ctx, fmt.Sprintf("items/%s/", userID))
	if err != nil {
		return n, fmt.Errorf("failed to purge storage for user %s: %w", userID, err)
	}
	return n, nil
}
