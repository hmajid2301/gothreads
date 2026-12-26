package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/clock"
	"gothreads/internal/store/db"
)

var (
	ErrLeftOnInFuture          = errors.New("left date is in the future")
	ErrLeftOnBeforeAcquired    = errors.New("left date is before the item was acquired")
	ErrArchiveAmountNotAllowed = errors.New("only sold or returned items have an amount")
	ErrAcquiredAfterLeftOn     = errors.New("acquired date is after the item left")
	ErrInvalidArchiveDetails   = errors.New("invalid archive details")
	ErrInvalidMoney            = errors.New("invalid amount")
)

type ArchiveOption struct {
	Value string
	Label string
}

var ArchiveDestinations = []ArchiveOption{
	{Value: "sold", Label: "Sold"},
	{Value: "donated", Label: "Donated"},
	{Value: "gave_away", Label: "Gave away"},
	{Value: "recycled", Label: "Recycled"},
	{Value: "binned", Label: "Binned"},
	{Value: "lost", Label: "Lost"},
	{Value: "returned", Label: "Returned"},
	{Value: "other", Label: "Other"},
}

var ArchiveWhys = []ArchiveOption{
	{Value: "worn_out", Label: "Worn out"},
	{Value: "doesnt_fit", Label: "Doesn't fit"},
	{Value: "not_my_style", Label: "Not my style"},
	{Value: "upgraded", Label: "Upgraded / replaced"},
	{Value: "damaged", Label: "Damaged"},
	{Value: "other", Label: "Other"},
}

const ArchiveNone = "none"

type ArchiveDetails struct {
	Destination string
	Why         string
	Amount      *Money
	LeftOn      *time.Time
}

func archiveLabel(options []ArchiveOption, value string) string {
	for _, o := range options {
		if o.Value == value {
			return o.Label
		}
	}
	return ""
}

func ArchiveDestinationLabel(value string) string {
	return archiveLabel(ArchiveDestinations, value)
}

func ArchiveWhyLabel(value string) string {
	return archiveLabel(ArchiveWhys, value)
}

func ArchiveTakesAmount(destination string) bool {
	return destination == "sold" || destination == "returned"
}

func validArchiveOption(options []ArchiveOption, value string) bool {
	return value == "" || slices.ContainsFunc(options, func(o ArchiveOption) bool { return o.Value == value })
}

func ParseMoney(amount, currency string) (*Money, error) {
	if amount == "" {
		return nil, nil
	}
	whole, frac, _ := strings.Cut(amount, ".")
	if whole == "" || len(frac) > 2 || !allDigits(whole) || !allDigits(frac) {
		return nil, ErrInvalidMoney
	}
	minor, err := strconv.ParseInt(whole+(frac + "00")[:2], 10, 64)
	if err != nil {
		return nil, ErrInvalidMoney
	}
	return &Money{Minor: minor, Currency: currency}, nil
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func archiveDetailsFromRow(row db.Item) ArchiveDetails {
	details := ArchiveDetails{Destination: rowString(row.ArchiveDestination), Why: rowString(row.ArchiveWhy)}
	if row.ArchiveAmountMinor != nil && row.ArchiveCurrency != nil {
		details.Amount = &Money{Minor: *row.ArchiveAmountMinor, Currency: *row.ArchiveCurrency}
	}
	if row.LeftOn.Valid {
		leftOn := row.LeftOn.Time
		details.LeftOn = &leftOn
	}
	return details
}

func (s *ItemService) today(ctx context.Context) time.Time {
	return clock.TodayAt(s.now(), clock.Location(ctx))
}

func sameDay(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *ItemService) validateArchive(ctx context.Context, item Item, details *ArchiveDetails) error {
	if !validArchiveOption(ArchiveDestinations, details.Destination) || !validArchiveOption(ArchiveWhys, details.Why) {
		return fmt.Errorf("%w: unknown destination or why", ErrInvalidArchiveDetails)
	}
	if details.LeftOn == nil {
		today := s.today(ctx)
		details.LeftOn = &today
	}
	leftOn := dateOnly(*details.LeftOn)
	details.LeftOn = &leftOn
	// A day's slack covers a browser whose zone is ahead of the saved location's.
	if leftOn.After(s.today(ctx).AddDate(0, 0, 1)) {
		return ErrLeftOnInFuture
	}
	// Backfilled and bulk rows can already break this rule, so only check a date that is new.
	if !item.Archived || !sameDay(item.Archive.LeftOn, details.LeftOn) {
		got := dateOnly(item.CreatedAt)
		if item.AcquiredOn != nil {
			got = dateOnly(*item.AcquiredOn)
		}
		if leftOn.Before(got) {
			return ErrLeftOnBeforeAcquired
		}
	}
	if details.Amount != nil && !ArchiveTakesAmount(details.Destination) {
		return ErrArchiveAmountNotAllowed
	}
	return nil
}

func archivedParams(itemID uuid.UUID, note string, details ArchiveDetails) db.SetItemArchivedParams {
	params := db.SetItemArchivedParams{
		ID:          itemID,
		Archived:    true,
		Note:        optionalStringParam(note),
		Destination: optionalStringParam(details.Destination),
		Why:         optionalStringParam(details.Why),
	}
	params.AmountMinor, params.Currency = itemPriceParams(details.Amount)
	if details.LeftOn != nil {
		params.LeftOn = pgtype.Date{Time: *details.LeftOn, Valid: true}
	}
	return params
}

func (s *ItemService) writeArchived(ctx context.Context, params db.SetItemArchivedParams) (Item, error) {
	row, err := s.queries.SetItemArchived(ctx, params)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to set item archived: %w", err)
	}
	requestAchievementsSweep(ctx, s.achievements)
	return ItemFromRow(row), nil
}

type UpdateArchiveDetailsInput struct {
	ItemID      uuid.UUID
	Note        *string
	Destination *string
	Why         *string
	Amount      *string
	Currency    *string
	LeftOn      *string
}

func (s *ItemService) loadItem(ctx context.Context, itemID uuid.UUID) (Item, error) {
	row, err := s.queries.GetItem(ctx, itemID)
	if err != nil {
		if isRowNotFound(err) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}
	return ItemFromRow(row.Item), nil
}

func (s *ItemService) UpdateArchiveDetails(ctx context.Context, in UpdateArchiveDetailsInput) (Item, error) {
	item, err := s.loadItem(ctx, in.ItemID)
	if err != nil {
		return Item{}, err
	}

	note, details := "", ArchiveDetails{}
	if item.Archived {
		note, details = item.ArchivedNote, item.Archive
	}
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	if in.Destination != nil {
		details.Destination = *in.Destination
	}
	if in.Why != nil {
		details.Why = *in.Why
	}
	if in.LeftOn != nil {
		day, err := time.Parse(time.DateOnly, *in.LeftOn)
		if err != nil {
			return Item{}, fmt.Errorf("%w: left_on must be a YYYY-MM-DD date", ErrInvalidArchiveDetails)
		}
		details.LeftOn = &day
	}
	if err := s.mergeArchiveAmount(item, in, &details); err != nil {
		return Item{}, err
	}

	if err := s.validateArchive(ctx, item, &details); err != nil {
		return Item{}, err
	}
	return s.writeArchived(ctx, archivedParams(item.ID, note, details))
}

func (s *ItemService) mergeArchiveAmount(item Item, in UpdateArchiveDetailsInput, details *ArchiveDetails) error {
	if in.Amount == nil || *in.Amount == "" {
		if in.Amount != nil || !ArchiveTakesAmount(details.Destination) {
			details.Amount = nil
		}
		if in.Currency != nil && details.Amount != nil {
			details.Amount = &Money{Minor: details.Amount.Minor, Currency: *in.Currency}
		}
		return nil
	}

	var currency string
	switch {
	case in.Currency != nil && *in.Currency != "":
		currency = *in.Currency
	case details.Amount != nil:
		currency = details.Amount.Currency
	case item.Price != nil:
		currency = item.Price.Currency
	default:
		return fmt.Errorf("%w: currency required", ErrInvalidArchiveDetails)
	}
	if !validCurrency(currency) {
		return fmt.Errorf("%w: currency must be a three-letter code like GBP", ErrInvalidArchiveDetails)
	}
	amount, err := ParseMoney(*in.Amount, currency)
	if err != nil {
		return fmt.Errorf("%w: amount must be a positive amount like 35.00", ErrInvalidArchiveDetails)
	}
	details.Amount = amount
	return nil
}

func validCurrency(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, c := range code {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}
