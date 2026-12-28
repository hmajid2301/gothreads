package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/clock"
	"gothreads/internal/service/imageprocessing"
)

var (
	ErrRepairNotFound     = errors.New("repair not found")
	ErrRepairDateInFuture = errors.New("repair date is in the future")
	ErrRepairDateOrder    = errors.New("repair dates are out of order")
	ErrRepairStateChange  = errors.New("an edit can't open or close a repair")
	ErrRepairAlreadyOpen  = errors.New("repair is already open")
	ErrRepairAlreadyDone  = errors.New("repair is already done")
	ErrRepairPhotoLimit   = errors.New("repair photo limit reached")
	ErrInvalidRepair      = errors.New("invalid repair")
)

const (
	MaxRepairPhotos      = 4
	MaxRepairDescription = 200
	MaxRepairDoneBy      = 100

	RepairModeAway = "away"
	RepairModeDone = "done"

	RepairPhotoBefore = "before"
	RepairPhotoAfter  = "after"

	RepairConflictCalendar = "calendar"
	RepairConflictTripDay  = "trip_day"
	RepairConflictTripBag  = "trip_bag"
)

var RepairKinds = []ArchiveOption{
	{Value: "alteration", Label: "Tailoring / alteration"},
	{Value: "repair", Label: "Repair"},
	{Value: "shoe_repair", Label: "Shoe repair"},
	{Value: "cleaning", Label: "Dry clean / professional clean"},
	{Value: "care", Label: "Care"},
	{Value: "other", Label: "Other"},
}

var RepairPhotoStages = []ArchiveOption{
	{Value: RepairPhotoBefore, Label: "Before"},
	{Value: RepairPhotoAfter, Label: "After"},
}

func RepairKindLabel(kind string) string {
	return archiveLabel(RepairKinds, kind)
}

type Repair struct {
	ID, ItemID         uuid.UUID
	Kind               string
	Description        string
	Cost               *Money
	DoneBy             string
	DroppedOn          *time.Time
	DueOn, DoneOn      *time.Time
	Photos             []RepairPhoto
	CreatedAt          time.Time
	ItemName           string
	ItemImageURL       string
	ItemImageLuminance *float32
	ItemArchived       bool
}

type RepairPhoto struct {
	ID       uuid.UUID
	Stage    string
	ImageURL string
}

func (r Repair) Open() bool {
	return r.DoneOn == nil
}

func (r Repair) Overdue(today time.Time) bool {
	return r.Open() && r.DueOn != nil && dateOnly(*r.DueOn).Before(dateOnly(today))
}

type RepairWrite struct {
	ID          uuid.UUID
	ItemID      uuid.UUID
	Kind        string
	Description string
	Cost        *Money
	DoneBy      string
	DroppedOn   *time.Time
	DueOn       *time.Time
	DoneOn      *time.Time
}

type RepairFilter struct {
	Open            *bool
	IncludeArchived bool
	WithoutPhotos   bool
}

type AddRepairPhotoParams struct {
	RepairID  uuid.UUID
	Stage     string
	UploadKey string
	MaxPhotos int
}

type DeleteRepairPhotoInput struct {
	RepairID, PhotoID uuid.UUID
}

type RepairConflictsInput struct {
	ItemID      uuid.UUID
	From, Until *time.Time
}

type RepairConflict struct {
	Date  *time.Time
	Kind  string
	Label string
	URL   string
}

type RepairConflictRow struct {
	Kind     string
	Date     *time.Time
	TripID   uuid.UUID
	Name     string
	From, To time.Time
}

type RepairCalendarConflictsInput struct {
	ItemIDs []uuid.UUID
	From    time.Time
}

type RepairCalendarConflictRow struct {
	ItemID uuid.UUID
	Date   time.Time
	Name   string
}

type RepairStore interface {
	CreateRepair(ctx context.Context, in RepairWrite) (Repair, error)
	GetRepair(ctx context.Context, id uuid.UUID) (Repair, error)
	UpdateRepair(ctx context.Context, in RepairWrite) (Repair, error)
	DeleteRepair(ctx context.Context, id uuid.UUID) error
	ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]Repair, error)
	ListRepairs(ctx context.Context, filter RepairFilter) ([]Repair, error)
	RecordReplacementImage(ctx context.Context, key string) error
	AddRepairPhoto(ctx context.Context, in AddRepairPhotoParams) (RepairPhoto, error)
	DeleteRepairPhoto(ctx context.Context, in DeleteRepairPhotoInput) error
	ListRepairConflicts(ctx context.Context, in RepairConflictsInput) ([]RepairConflictRow, error)
	ListRepairCalendarConflicts(ctx context.Context, in RepairCalendarConflictsInput) ([]RepairCalendarConflictRow, error)
	ListRepairShops(ctx context.Context, limit int) ([]RepairShopRow, error)
	SumRepairCostByMonth(ctx context.Context, in RepairSpendRange) ([]RepairMonthCost, error)
	SumRepairCostByShop(ctx context.Context, in RepairSpendRange) ([]RepairShopCost, error)
	ListRepairCareRows(ctx context.Context) ([]RepairCareRow, error)
}

type RepairService struct {
	logger *slog.Logger
	store  RepairStore
	images ImageStorage
	now    func() time.Time
}

type NewRepairServiceInput struct {
	Logger *slog.Logger
	Store  RepairStore
	Images ImageStorage
	Now    func() time.Time
}

func NewRepairService(in NewRepairServiceInput) *RepairService {
	if in.Now == nil {
		in.Now = time.Now
	}
	if in.Logger == nil {
		in.Logger = slog.Default()
	}
	return &RepairService{logger: in.Logger, store: in.Store, images: in.Images, now: in.Now}
}

func (s *RepairService) Today(ctx context.Context) time.Time {
	return clock.TodayAt(s.now(), clock.Location(ctx))
}

type LogRepairInput struct {
	ItemID      uuid.UUID
	Mode        string
	Kind        string
	Description string
	Cost        *Money
	DoneBy      string
	DroppedOn   *time.Time
	DueOn       *time.Time
	DoneOn      *time.Time
}

func (s *RepairService) LogRepair(ctx context.Context, in LogRepairInput) (Repair, error) {
	today := s.Today(ctx)
	write := RepairWrite{ItemID: in.ItemID, Kind: in.Kind, Description: in.Description, Cost: in.Cost, DoneBy: in.DoneBy, DroppedOn: in.DroppedOn}
	switch in.Mode {
	case RepairModeAway:
		write.DueOn = in.DueOn
		if write.DroppedOn == nil {
			write.DroppedOn = &today
		}
	case RepairModeDone:
		write.DoneOn = in.DoneOn
		if write.DoneOn == nil {
			write.DoneOn = &today
		}
	default:
		return Repair{}, fmt.Errorf("%w: mode must be away or done", ErrInvalidRepair)
	}
	if err := s.validate(ctx, &write); err != nil {
		return Repair{}, err
	}
	repair, err := s.store.CreateRepair(ctx, write)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Repair{}, ErrItemNotFound
		}
		return Repair{}, fmt.Errorf("failed to log repair: %w", err)
	}
	return repair, nil
}

type UpdateRepairInput struct {
	ID          uuid.UUID
	Kind        string
	Description string
	Cost        *Money
	DoneBy      string
	DroppedOn   *time.Time
	DueOn       *time.Time
	DoneOn      *time.Time
}

func (s *RepairService) UpdateRepair(ctx context.Context, in UpdateRepairInput) (Repair, error) {
	current, err := s.GetRepair(ctx, in.ID)
	if err != nil {
		return Repair{}, err
	}
	if current.Open() != (in.DoneOn == nil) {
		return Repair{}, ErrRepairStateChange
	}
	write := RepairWrite{
		ID: in.ID, ItemID: current.ItemID, Kind: in.Kind, Description: in.Description, Cost: in.Cost, DoneBy: in.DoneBy,
		DroppedOn: in.DroppedOn, DueOn: in.DueOn, DoneOn: in.DoneOn,
	}
	if current.Open() && write.DroppedOn == nil {
		write.DroppedOn = current.DroppedOn
	}
	if !current.Open() {
		write.DueOn = current.DueOn
	}
	if err := s.validate(ctx, &write); err != nil {
		return Repair{}, err
	}
	return s.write(ctx, write)
}

type CompleteRepairInput struct {
	ID     uuid.UUID
	DoneOn *time.Time
	Cost   *Money
	DoneBy *string
}

func (s *RepairService) CompleteRepair(ctx context.Context, in CompleteRepairInput) (Repair, error) {
	current, err := s.GetRepair(ctx, in.ID)
	if err != nil {
		return Repair{}, err
	}
	if !current.Open() {
		return Repair{}, ErrRepairAlreadyDone
	}
	write := writeFromRepair(current)
	write.DoneOn = in.DoneOn
	if write.DoneOn == nil {
		today := s.Today(ctx)
		write.DoneOn = &today
	}
	if in.Cost != nil {
		write.Cost = in.Cost
	}
	if in.DoneBy != nil {
		write.DoneBy = *in.DoneBy
	}
	if err := s.validate(ctx, &write); err != nil {
		return Repair{}, err
	}
	return s.write(ctx, write)
}

func (s *RepairService) ReopenRepair(ctx context.Context, id uuid.UUID) (Repair, error) {
	current, err := s.GetRepair(ctx, id)
	if err != nil {
		return Repair{}, err
	}
	if current.Open() {
		return Repair{}, ErrRepairAlreadyOpen
	}
	write := writeFromRepair(current)
	if write.DroppedOn == nil {
		write.DroppedOn = current.DoneOn
	}
	write.DoneOn = nil
	return s.write(ctx, write)
}

func (s *RepairService) DeleteRepair(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteRepair(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrRepairNotFound
		}
		return fmt.Errorf("failed to delete repair: %w", err)
	}
	return nil
}

func (s *RepairService) GetRepair(ctx context.Context, id uuid.UUID) (Repair, error) {
	repair, err := s.store.GetRepair(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Repair{}, ErrRepairNotFound
		}
		return Repair{}, fmt.Errorf("failed to get repair: %w", err)
	}
	return repair, nil
}

func (s *RepairService) ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]Repair, error) {
	repairs, err := s.store.ListItemRepairs(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item repairs: %w", err)
	}
	return repairs, nil
}

func (s *RepairService) ListRepairs(ctx context.Context, filter RepairFilter) ([]Repair, error) {
	repairs, err := s.store.ListRepairs(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list repairs: %w", err)
	}
	return repairs, nil
}

func (s *RepairService) RepairConflicts(ctx context.Context, in RepairConflictsInput) ([]RepairConflict, error) {
	if in.From == nil {
		today := s.Today(ctx)
		in.From = &today
	}
	rows, err := s.store.ListRepairConflicts(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("failed to list repair conflicts: %w", err)
	}
	conflicts := make([]RepairConflict, 0, len(rows))
	for _, row := range rows {
		conflicts = append(conflicts, repairConflict(row))
	}
	return conflicts, nil
}

func repairConflict(row RepairConflictRow) RepairConflict {
	tripURL := fmt.Sprintf("/trips/%s", row.TripID)
	switch row.Kind {
	case RepairConflictCalendar:
		label := row.Date.Format("Mon 2 Jan")
		if row.Name != "" {
			label = fmt.Sprintf("%s · %s", label, row.Name)
		}
		return RepairConflict{Date: row.Date, Kind: row.Kind, Label: label, URL: fmt.Sprintf("/calendar?view=week&date=%s", row.Date.Format(time.DateOnly))}
	case RepairConflictTripDay:
		return RepairConflict{Date: row.Date, Kind: row.Kind, Label: fmt.Sprintf("%s · %s", row.Date.Format("Mon 2 Jan"), row.Name), URL: tripURL}
	default:
		return RepairConflict{Kind: RepairConflictTripBag, Label: fmt.Sprintf("Packed for %s (%s)", row.Name, dateSpanLabel(row.From, row.To)), URL: tripURL}
	}
}

func dateSpanLabel(from, to time.Time) string {
	switch {
	case from.Year() != to.Year():
		return fmt.Sprintf("%s – %s", from.Format("2 Jan 2006"), to.Format("2 Jan 2006"))
	case from.Month() != to.Month():
		return fmt.Sprintf("%s – %s", from.Format("2 Jan"), to.Format("2 Jan"))
	default:
		return fmt.Sprintf("%d–%s", from.Day(), to.Format("2 Jan"))
	}
}

type AddRepairPhotoInput struct {
	UserID    uuid.UUID
	RepairID  uuid.UUID
	Stage     string
	ImageData []byte
}

func (s *RepairService) AddRepairPhoto(ctx context.Context, in AddRepairPhotoInput) (Repair, error) {
	if !validArchiveOption(RepairPhotoStages, in.Stage) || in.Stage == "" {
		return Repair{}, fmt.Errorf("%w: stage must be before or after", ErrInvalidRepair)
	}
	repair, err := s.GetRepair(ctx, in.RepairID)
	if err != nil {
		return Repair{}, err
	}
	if len(repair.Photos) >= MaxRepairPhotos {
		return Repair{}, ErrRepairPhotoLimit
	}

	processed, err := imageprocessing.ProcessImage(in.ImageData)
	if err != nil {
		return Repair{}, fmt.Errorf("failed to process repair photo: %w", err)
	}
	media := imageprocessing.DetectMedia(processed)
	key := RepairPhotoKey(in.UserID, in.RepairID, media.Extension)
	if err := s.uploadCandidate(ctx, in.UserID, key, processed, media.ContentType); err != nil {
		return Repair{}, fmt.Errorf("failed to upload repair photo: %w", err)
	}

	if _, err := s.store.AddRepairPhoto(ctx, AddRepairPhotoParams{RepairID: in.RepairID, Stage: in.Stage, UploadKey: key, MaxPhotos: MaxRepairPhotos}); err != nil {
		if errors.Is(err, ErrRepairPhotoLimit) {
			return Repair{}, ErrRepairPhotoLimit
		}
		if errors.Is(err, ErrNotFound) {
			return Repair{}, ErrRepairNotFound
		}
		return Repair{}, fmt.Errorf("failed to save repair photo: %w", err)
	}
	return s.GetRepair(ctx, in.RepairID)
}

func (s *RepairService) uploadCandidate(ctx context.Context, userID uuid.UUID, key string, data []byte, contentType string) error {
	// The write deadline must be shorter than the orphan grace period.
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := s.store.RecordReplacementImage(ctx, key); err != nil {
		return err
	}
	return s.images.UploadImage(ctx, userID, data, key, contentType)
}

func (s *RepairService) DeleteRepairPhoto(ctx context.Context, in DeleteRepairPhotoInput) (Repair, error) {
	if err := s.store.DeleteRepairPhoto(ctx, in); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Repair{}, ErrRepairNotFound
		}
		return Repair{}, fmt.Errorf("failed to delete repair photo: %w", err)
	}
	return s.GetRepair(ctx, in.RepairID)
}

func (s *RepairService) write(ctx context.Context, write RepairWrite) (Repair, error) {
	repair, err := s.store.UpdateRepair(ctx, write)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Repair{}, ErrRepairNotFound
		}
		return Repair{}, fmt.Errorf("failed to save repair: %w", err)
	}
	return repair, nil
}

func (s *RepairService) validate(ctx context.Context, w *RepairWrite) error {
	w.Description = strings.TrimSpace(w.Description)
	w.DoneBy = strings.TrimSpace(w.DoneBy)
	switch {
	case w.Kind == "" || !validArchiveOption(RepairKinds, w.Kind):
		return fmt.Errorf("%w: unknown kind", ErrInvalidRepair)
	case w.Description == "" || len([]rune(w.Description)) > MaxRepairDescription:
		return fmt.Errorf("%w: description must be 1 to %d characters", ErrInvalidRepair, MaxRepairDescription)
	case len([]rune(w.DoneBy)) > MaxRepairDoneBy:
		return fmt.Errorf("%w: who must be at most %d characters", ErrInvalidRepair, MaxRepairDoneBy)
	case w.Cost != nil && (w.Cost.Minor < 0 || !validCurrency(w.Cost.Currency)):
		return fmt.Errorf("%w: cost needs a three-letter currency like GBP", ErrInvalidRepair)
	}
	w.DroppedOn, w.DueOn, w.DoneOn = datePtr(w.DroppedOn), datePtr(w.DueOn), datePtr(w.DoneOn)
	// A day's slack covers a browser whose zone is ahead of the saved location's.
	limit := s.Today(ctx).AddDate(0, 0, 1)
	for _, day := range []*time.Time{w.DroppedOn, w.DoneOn} {
		if day != nil && day.After(limit) {
			return ErrRepairDateInFuture
		}
	}
	if w.DroppedOn != nil {
		for _, day := range []*time.Time{w.DueOn, w.DoneOn} {
			if day != nil && day.Before(*w.DroppedOn) {
				return ErrRepairDateOrder
			}
		}
	}
	return nil
}

func writeFromRepair(r Repair) RepairWrite {
	return RepairWrite{
		ID: r.ID, ItemID: r.ItemID, Kind: r.Kind, Description: r.Description, Cost: r.Cost, DoneBy: r.DoneBy,
		DroppedOn: r.DroppedOn, DueOn: r.DueOn, DoneOn: r.DoneOn,
	}
}

func datePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	day := dateOnly(*t)
	return &day
}

func dateFromRow(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	day := d.Time
	return &day
}

func repairSince(r Repair, since time.Time) bool {
	on := r.DoneOn
	if on == nil {
		on = r.DroppedOn
	}
	return on != nil && !dateOnly(*on).Before(dateOnly(since))
}

func RepairSpend(repairs []Repair, since time.Time) []Money {
	totals := map[string]int64{}
	for _, r := range repairs {
		if r.Cost == nil {
			continue
		}
		if !repairSince(r, since) {
			continue
		}
		totals[r.Cost.Currency] += r.Cost.Minor
	}
	out := make([]Money, 0, len(totals))
	for currency, minor := range totals {
		out = append(out, Money{Minor: minor, Currency: currency})
	}
	slices.SortFunc(out, func(a, b Money) int { return cmp.Compare(a.Currency, b.Currency) })
	return out
}

type RepairCount struct {
	ItemID   uuid.UUID
	ItemName string
	Count    int
}

func MostRepaired(repairs []Repair, n int) []RepairCount {
	counts := map[uuid.UUID]*RepairCount{}
	for _, r := range repairs {
		c, ok := counts[r.ItemID]
		if !ok {
			c = &RepairCount{ItemID: r.ItemID, ItemName: r.ItemName}
			counts[r.ItemID] = c
		}
		c.Count++
	}
	out := make([]RepairCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b RepairCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.ItemName, b.ItemName), cmp.Compare(a.ItemID.String(), b.ItemID.String()))
	})
	if n >= 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

const repairInsightsTopN = 3

type RepairsSummary struct {
	Spend []Money
	Count int
	Top   []RepairCount
}

func RepairsInsight(repairs []Repair, since time.Time) *RepairsSummary {
	if len(repairs) == 0 {
		return nil
	}
	inRange := slices.DeleteFunc(slices.Clone(repairs), func(r Repair) bool { return !repairSince(r, since) })
	return &RepairsSummary{Spend: RepairSpend(repairs, since), Count: len(inRange), Top: MostRepaired(inRange, repairInsightsTopN)}
}
