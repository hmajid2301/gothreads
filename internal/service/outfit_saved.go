package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/store/db"
)

var (
	ErrOutfitWorn      = errors.New("outfit has worn days, so it can't be deleted")
	ErrOutfitNeverWorn = errors.New("outfit has no worn days")
)

type SaveOutfitInput struct {
	ID   uuid.UUID
	Name string
}

func (s *OutfitService) SaveOutfit(ctx context.Context, in SaveOutfitInput) (Outfit, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		current, err := s.queries.GetOutfit(ctx, in.ID)
		if err != nil {
			if isRowNotFound(err) {
				return Outfit{}, ErrOutfitNotFound
			}
			return Outfit{}, fmt.Errorf("failed to get outfit: %w", err)
		}
		name = current.Name
	}
	row, err := s.queries.SaveOutfit(ctx, db.SaveOutfitParams{ID: in.ID, Name: name})
	if err != nil {
		if isRowNotFound(err) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("failed to save outfit: %w", err)
	}
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return outfitFromRow(row), nil
}

func (s *OutfitService) RemoveFromSaved(ctx context.Context, outfitID uuid.UUID) (Outfit, error) {
	row, err := s.queries.UnsaveOutfit(ctx, outfitID)
	if err == nil {
		return outfitFromRow(row), nil
	}
	if !isRowNotFound(err) {
		return Outfit{}, fmt.Errorf("failed to remove outfit from saved: %w", err)
	}
	exists, err := s.queries.OutfitExists(ctx, outfitID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to check outfit: %w", err)
	}
	if exists {
		return Outfit{}, ErrOutfitNeverWorn
	}
	return Outfit{}, ErrOutfitNotFound
}

type OutfitDayRef struct {
	Day    time.Time
	Status OutfitDayStatus
}

type WornOutfit struct {
	Outfit Outfit
	Days   []OutfitDayRef
}

func (w WornOutfit) LastWorn() time.Time {
	for _, d := range w.Days {
		if d.Status == OutfitDayWorn {
			return d.Day
		}
	}
	return time.Time{}
}

func (s *OutfitService) ListWornOutfits(ctx context.Context) ([]WornOutfit, error) {
	outfits, err := s.FilterOutfits(ctx, OutfitFilter{Saved: OutfitsUnsaved})
	if err != nil {
		return nil, fmt.Errorf("failed to list unsaved outfits: %w", err)
	}
	rows, err := s.queries.ListUnsavedOutfitDays(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list unsaved outfit days: %w", err)
	}
	days := make(map[uuid.UUID][]OutfitDayRef, len(outfits))
	for _, r := range rows {
		days[r.OutfitID] = append(days[r.OutfitID], OutfitDayRef{Day: r.WornOn.Time, Status: OutfitDayStatus(r.Status)})
	}
	worn := make([]WornOutfit, len(outfits))
	for i, o := range outfits {
		worn[i] = WornOutfit{Outfit: o, Days: days[o.ID]}
	}
	slices.SortStableFunc(worn, compareWorn)
	return worn, nil
}

func compareWorn(a, b WornOutfit) int {
	la, lb := a.LastWorn(), b.LastWorn()
	switch {
	case la.IsZero() && !lb.IsZero():
		return 1
	case !la.IsZero() && lb.IsZero():
		return -1
	case !la.IsZero():
		return cmp.Or(lb.Compare(la), cmp.Compare(a.Outfit.Name, b.Outfit.Name))
	}
	return cmp.Or(nextPlanned(a).Compare(nextPlanned(b)), cmp.Compare(a.Outfit.Name, b.Outfit.Name))
}

func nextPlanned(w WornOutfit) time.Time {
	if len(w.Days) == 0 {
		return time.Time{}
	}
	return w.Days[len(w.Days)-1].Day
}
