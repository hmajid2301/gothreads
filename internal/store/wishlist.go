package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type WishlistStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewWishlistStore(pool *pgxpool.Pool) *WishlistStore {
	return &WishlistStore{pool: pool, queries: db.New(pool)}
}

func (s *WishlistStore) ListWants(ctx context.Context) ([]service.Want, error) {
	rows, err := s.queries.ListWants(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list wants: %w", err)
	}
	wants := make([]service.Want, len(rows))
	if len(rows) == 0 {
		return wants, nil
	}
	positions := make(map[uuid.UUID]int, len(rows))
	for i, row := range rows {
		wants[i] = toWant(row)
		positions[row.ID] = i
	}
	links, err := s.queries.ListWantLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list want links: %w", err)
	}
	for _, link := range links {
		if index, ok := positions[link.WantID]; ok {
			wants[index].Links = append(wants[index].Links, toWantLink(link))
		}
	}
	return wants, nil
}

func (s *WishlistStore) CreateWant(ctx context.Context, input service.CreateWantInput) (service.Want, error) {
	if input.Kind == service.WantProduct && input.URL == "" {
		return service.Want{}, service.ErrInvalidWant
	}
	var want service.Want
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		row, err := q.CreateWant(ctx, db.CreateWantParams{
			Kind: string(input.Kind), Name: input.Name, Notes: input.Notes,
			Brand: nullableText(input.Brand), Category: nullableText(input.Category),
			SizeSystem: sizeSystemText(input.Size), SizeValue: sizeValueText(input.Size),
		})
		if err != nil {
			return err
		}
		want = toWant(row)
		if input.URL != "" {
			link, err := q.CreateWantLink(ctx, db.CreateWantLinkParams{WantID: row.ID, Kind: row.Kind, Url: input.URL})
			if err != nil {
				return err
			}
			want.Links = []service.WantLink{toWantLink(link)}
		}
		return nil
	})
	if err != nil {
		return service.Want{}, fmt.Errorf("failed to create want: %w", err)
	}
	return want, nil
}

func (s *WishlistStore) UpdateWant(ctx context.Context, input service.UpdateWantInput) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		kind, err := q.UpdateWant(ctx, db.UpdateWantParams{
			ID: input.ID, Name: input.Name, Notes: input.Notes,
			Brand: nullableText(input.Brand), Category: nullableText(input.Category),
			SizeSystem: sizeSystemText(input.Size), SizeValue: sizeValueText(input.Size),
		})
		if err != nil {
			return mapNotFound(err)
		}
		if service.WantKind(kind) != service.WantProduct {
			return nil
		}
		if input.URL == "" {
			return service.ErrInvalidWant
		}
		_, err = q.ReplaceProductWantLink(ctx, db.ReplaceProductWantLinkParams{WantID: input.ID, Url: input.URL})
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to update want: %w", err)
	}
	return nil
}

func (s *WishlistStore) DeleteWant(ctx context.Context, id uuid.UUID) error {
	count, err := s.queries.DeleteWant(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete want: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *WishlistStore) AddWantLink(ctx context.Context, input service.AddWantLinkInput) error {
	_, err := s.queries.CreateWantLink(ctx, db.CreateWantLinkParams{WantID: input.WantID, Kind: string(service.WantStyle), Url: input.URL})
	if err != nil {
		return fmt.Errorf("failed to add want link: %w", mapNotFound(err))
	}
	return nil
}

func (s *WishlistStore) RemoveWantLink(ctx context.Context, key service.WantLinkKey) error {
	count, err := s.queries.DeleteStyleWantLink(ctx, db.DeleteStyleWantLinkParams{WantID: key.WantID, LinkID: key.LinkID})
	if err != nil {
		return fmt.Errorf("failed to remove want link: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *WishlistStore) GetWantLink(ctx context.Context, key service.WantLinkKey) (service.WantLink, error) {
	row, err := s.queries.GetWantLink(ctx, db.GetWantLinkParams{WantID: key.WantID, LinkID: key.LinkID})
	if err != nil {
		return service.WantLink{}, fmt.Errorf("failed to get want link: %w", mapNotFound(err))
	}
	return toWantLink(row), nil
}

func (s *WishlistStore) SetWantLinkPrice(ctx context.Context, input service.SetWantLinkPriceInput) error {
	count, err := s.queries.SetWantLinkPrice(ctx, db.SetWantLinkPriceParams{
		WantID: input.Key.WantID, LinkID: input.Key.LinkID, Url: input.URL,
		PriceMinor: &input.Price.Minor, Currency: &input.Price.Currency,
	})
	if err != nil {
		return fmt.Errorf("failed to set want link price: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *WishlistStore) GetWant(ctx context.Context, id uuid.UUID) (service.Want, error) {
	row, err := s.queries.GetWant(ctx, id)
	if err != nil {
		return service.Want{}, fmt.Errorf("failed to get want: %w", mapNotFound(err))
	}
	want := toWant(row)
	links, err := s.queries.ListLinksForWant(ctx, id)
	if err != nil {
		return service.Want{}, fmt.Errorf("failed to list want links: %w", err)
	}
	for _, link := range links {
		want.Links = append(want.Links, toWantLink(link))
	}
	return want, nil
}

func (s *WishlistStore) FillWantDetails(ctx context.Context, input service.FillWantDetailsInput) error {
	count, err := s.queries.FillWantDetails(ctx, db.FillWantDetailsParams{
		ID: input.ID, Name: nullableText(input.Name), Placeholder: nullableText(input.Placeholder), Brand: nullableText(input.Brand), Category: nullableText(input.Category),
		SizeSystem: sizeSystemText(input.Size), SizeValue: sizeValueText(input.Size),
	})
	if err != nil {
		return fmt.Errorf("failed to fill want details: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *WishlistStore) SetWantFitLine(ctx context.Context, wantID uuid.UUID, line string) error {
	count, err := s.queries.SetWantFitLine(ctx, db.SetWantFitLineParams{ID: wantID, FitLine: nullableText(line)})
	if err != nil {
		return fmt.Errorf("failed to set want fit line: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func toWant(row db.Want) service.Want {
	want := service.Want{ID: row.ID, Kind: service.WantKind(row.Kind), Name: row.Name, Notes: row.Notes}
	if row.Brand != nil {
		want.Brand = *row.Brand
	}
	if row.Category != nil {
		want.Category = *row.Category
	}
	if row.SizeSystem != nil && row.SizeValue != nil {
		want.Size = &service.Size{System: service.SizeSystem(*row.SizeSystem), Value: *row.SizeValue}
	}
	if row.FitLine != nil {
		want.FitLine = *row.FitLine
	}
	return want
}

func nullableText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func sizeSystemText(size *service.Size) *string {
	if size == nil {
		return nil
	}
	return nullableText(string(size.System))
}

func sizeValueText(size *service.Size) *string {
	if size == nil {
		return nil
	}
	return nullableText(size.Value)
}

func toWantLink(row db.WantLink) service.WantLink {
	link := service.WantLink{ID: row.ID, URL: row.Url}
	if row.PriceMinor != nil && row.Currency != nil {
		link.Price = &service.Money{Minor: *row.PriceMinor, Currency: *row.Currency}
	}
	if row.CheckedAt.Valid {
		link.CheckedAt = &row.CheckedAt.Time
	}
	return link
}
