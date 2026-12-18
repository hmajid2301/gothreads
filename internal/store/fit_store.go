package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type FitStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewFitStore(pool *pgxpool.Pool) *FitStore {
	return &FitStore{pool: pool, queries: db.New(pool)}
}

func (s *FitStore) SetItemFit(ctx context.Context, in service.SetItemFitParams) error {
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		return setItemFit(ctx, s.queries.WithTx(tx), in)
	})
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			return err
		}
		return fmt.Errorf("failed to set item fit: %w", err)
	}
	return nil
}

func (s *FitStore) SaveFitCheck(ctx context.Context, in service.SetItemFitParams) error {
	level := int16(in.Level) //nolint:gosec // FitLevel is 1–5
	readyToCommit := false
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		n, err := q.SaveFitCheck(ctx, db.SaveFitCheckParams{ID: in.CheckID, ItemID: in.ItemID, Level: level})
		if err != nil {
			return err
		}
		if n == 0 {
			return repeatedFitCheckSave(ctx, q, in.CheckID, in.ItemID, level)
		}
		err = setItemFit(ctx, q, in)
		readyToCommit = err == nil
		return err
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errFitCheckAlreadySaved):
		return nil
	case errors.Is(err, service.ErrFitCheckState), errors.Is(err, service.ErrFitCheckNotFound), errors.Is(err, service.ErrItemNotFound):
		return err
	case readyToCommit && JobCommitOutcomeUnknown(err):
		return fmt.Errorf("failed to save fit check: %w", errors.Join(service.ErrFitSaveCommitUnknown, err))
	default:
		return fmt.Errorf("failed to save fit check: %w", err)
	}
}

var errFitCheckAlreadySaved = errors.New("fit check already saved at this level")

func repeatedFitCheckSave(ctx context.Context, q *db.Queries, checkID, itemID uuid.UUID, level int16) error {
	row, err := q.GetFitCheckSave(ctx, db.GetFitCheckSaveParams{ID: checkID, ItemID: itemID})
	if err != nil {
		return fitNotFound(err, service.ErrFitCheckNotFound, "failed to get fit check")
	}
	if row.Status == "saved" && row.SavedLevel != nil && *row.SavedLevel == level {
		return errFitCheckAlreadySaved
	}
	return service.ErrFitCheckState
}

func setItemFit(ctx context.Context, q *db.Queries, in service.SetItemFitParams) error {
	var level *int16
	var setBy *string
	checkID := fitNullUUID(in.CheckID)
	if in.Level != service.FitNone {
		l := int16(in.Level) //nolint:gosec // FitLevel is 1–5
		level = &l
		setBy = nullableText(string(in.SetBy))
	} else {
		checkID = uuid.NullUUID{}
	}
	n, err := q.SetItemFit(ctx, db.SetItemFitParams{ItemID: in.ItemID, Level: level, SetBy: setBy, CheckID: checkID})
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrItemNotFound
	}
	return q.InsertFitEvent(ctx, db.InsertFitEventParams{ItemID: in.ItemID, Level: level, SetBy: setBy, CheckID: checkID})
}

func (s *FitStore) ListFitEvents(ctx context.Context, itemID uuid.UUID) ([]service.FitEvent, error) {
	rows, err := s.queries.ListFitEvents(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit events: %w", err)
	}
	out := make([]service.FitEvent, len(rows))
	for i, r := range rows {
		out[i] = service.FitEvent{Level: levelFromRow(r.Level), SetBy: service.FitSetBy(ptrToString(r.SetBy)), CheckID: r.CheckID.UUID, CreatedAt: timeFromTimestamptz(r.CreatedAt)}
	}
	return out, nil
}

func (s *FitStore) UpsertFitPhoto(ctx context.Context, in service.UpsertFitPhotoParams) (service.FitPhoto, string, error) {
	r, err := s.queries.UpsertFitPhoto(ctx, db.UpsertFitPhotoParams{ItemID: in.ItemID, Pose: string(in.Pose), ImageKey: in.ImageKey})
	if err != nil {
		if errors.Is(mapNotFound(err), service.ErrNotFound) {
			return service.FitPhoto{}, "", service.ErrItemNotFound
		}
		return service.FitPhoto{}, "", fmt.Errorf("failed to save fit photo: %w", err)
	}
	return fitPhoto(r.ID, r.ItemID, r.Pose, r.ImageKey, r.CreatedAt), r.OldKey, nil
}

func (s *FitStore) DeleteFitPhoto(ctx context.Context, itemID uuid.UUID, pose service.FitPose) (string, error) {
	key, err := s.queries.DeleteFitPhoto(ctx, db.DeleteFitPhotoParams{ItemID: itemID, Pose: string(pose)})
	if err != nil {
		return "", fmt.Errorf("failed to delete fit photo: %w", mapNotFound(err))
	}
	return key, nil
}

func (s *FitStore) ListFitPhotos(ctx context.Context, itemID uuid.UUID) ([]service.FitPhoto, error) {
	rows, err := s.queries.ListFitPhotos(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit photos: %w", err)
	}
	out := make([]service.FitPhoto, len(rows))
	for i, r := range rows {
		out[i] = fitPhoto(r.ID, r.ItemID, r.Pose, r.ImageKey, r.CreatedAt)
	}
	return out, nil
}

func (s *FitStore) ListFitRules(ctx context.Context, category string) ([]service.FitRule, error) {
	rows, err := s.queries.ListFitRules(ctx, category)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit rules: %w", err)
	}
	out := make([]service.FitRule, len(rows))
	for i, r := range rows {
		out[i] = service.FitRule{ID: r.ID, Category: r.Category, Position: int(r.Position), Name: r.Name, Rule: r.Rule, GuideID: r.GuideID.UUID}
	}
	return out, nil
}

func (s *FitStore) ReplaceFitRules(ctx context.Context, category string, rules []service.FitRule) ([]service.FitRule, error) {
	out := make([]service.FitRule, 0, len(rules))
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.DeleteFitRules(ctx, category); err != nil {
			return err
		}
		for i, r := range rules {
			row, err := q.InsertFitRule(ctx, db.InsertFitRuleParams{
				Category: category,
				Position: int32(i), //nolint:gosec // bounded by service rule limit
				Name:     r.Name,
				Rule:     r.Rule,
				GuideID:  fitNullUUID(r.GuideID),
			})
			if err != nil {
				return err
			}
			out = append(out, service.FitRule{ID: row.ID, Category: row.Category, Position: int(row.Position), Name: row.Name, Rule: row.Rule, GuideID: row.GuideID.UUID})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to replace fit rules: %w", err)
	}
	return out, nil
}

func (s *FitStore) CreateFitGuide(ctx context.Context, g service.FitGuide) (service.FitGuide, error) {
	r, err := s.queries.CreateFitGuide(ctx, db.CreateFitGuideParams{
		Category: g.Category,
		ItemID:   fitNullUUID(g.ItemID),
		Kind:     g.Kind,
		Url:      nullableText(g.URL),
		ImageKey: nullableText(g.ImageKey),
		Title:    g.Title,
		Content:  nullableText(g.Content),
	})
	if err != nil {
		return service.FitGuide{}, fmt.Errorf("failed to create fit guide: %w", err)
	}
	return fitGuide(db.GetFitGuideRow(r)), nil
}

func (s *FitStore) ListFitGuides(ctx context.Context, category string, itemID uuid.UUID) ([]service.FitGuide, error) {
	rows, err := s.queries.ListFitGuides(ctx, db.ListFitGuidesParams{Category: category, ItemID: fitNullUUID(itemID)})
	if err != nil {
		return nil, fmt.Errorf("failed to list fit guides: %w", err)
	}
	out := make([]service.FitGuide, len(rows))
	for i, r := range rows {
		out[i] = fitGuide(db.GetFitGuideRow(r))
	}
	return out, nil
}

func (s *FitStore) GetFitGuide(ctx context.Context, id uuid.UUID) (service.FitGuide, error) {
	r, err := s.queries.GetFitGuide(ctx, id)
	if err != nil {
		return service.FitGuide{}, fitNotFound(err, service.ErrFitGuideNotFound, "failed to get fit guide")
	}
	return fitGuide(r), nil
}

func (s *FitStore) DeleteFitGuide(ctx context.Context, id uuid.UUID) (service.FitGuide, error) {
	r, err := s.queries.DeleteFitGuide(ctx, id)
	if err != nil {
		return service.FitGuide{}, fitNotFound(err, service.ErrFitGuideNotFound, "failed to delete fit guide")
	}
	return fitGuide(db.GetFitGuideRow(r)), nil
}

func (s *FitStore) CreateFitCheck(ctx context.Context, in service.CreateFitCheckParams) (service.FitCheck, error) {
	return CreateFitCheck(ctx, s.queries, in)
}

func CreateFitCheck(ctx context.Context, q *db.Queries, in service.CreateFitCheckParams) (service.FitCheck, error) {
	rules := in.Rules
	if rules == nil {
		rules = []service.FitRule{}
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return service.FitCheck{}, fmt.Errorf("failed to marshal fit rules: %w", err)
	}
	r, err := q.CreateFitCheck(ctx, db.CreateFitCheckParams{ID: fitNullUUID(in.ID), ItemID: in.ItemID, JobID: fitNullUUID(in.JobID), Rules: data})
	if err != nil {
		return service.FitCheck{}, fitNotFound(err, service.ErrItemNotFound, "failed to create fit check")
	}
	return fitCheck(db.GetFitCheckRow(r))
}

func (s *FitStore) GetFitCheck(ctx context.Context, id uuid.UUID) (service.FitCheck, error) {
	r, err := s.queries.GetFitCheck(ctx, id)
	if err != nil {
		return service.FitCheck{}, fitNotFound(err, service.ErrFitCheckNotFound, "failed to get fit check")
	}
	return fitCheck(r)
}

func (s *FitStore) LatestSavedFitCheck(ctx context.Context, itemID uuid.UUID) (service.FitCheck, error) {
	r, err := s.queries.LatestSavedFitCheck(ctx, itemID)
	if err != nil {
		return service.FitCheck{}, fitNotFound(err, service.ErrFitCheckNotFound, "failed to get latest fit check")
	}
	return fitCheck(db.GetFitCheckRow(r))
}

func (s *FitStore) FinishFitCheck(ctx context.Context, in service.FinishFitCheckParams) error {
	findings := in.Findings
	if findings == nil {
		findings = []service.FitFinding{}
	}
	data, err := json.Marshal(findings)
	if err != nil {
		return fmt.Errorf("failed to marshal fit findings: %w", err)
	}
	var level *int16
	if in.Level.Valid() {
		l := int16(in.Level) //nolint:gosec // FitLevel is 1–5
		level = &l
	}
	n, err := s.queries.FinishFitCheck(ctx, db.FinishFitCheckParams{
		ID:       in.ID,
		Status:   in.Status,
		Level:    level,
		Verdict:  nullableText(in.Verdict),
		Tip:      nullableText(in.Tip),
		Findings: data,
	})
	if err != nil {
		return fmt.Errorf("failed to finish fit check: %w", err)
	}
	if n == 0 {
		return service.ErrFitCheckState
	}
	return nil
}

func (s *FitStore) MarkFitCheck(ctx context.Context, in service.MarkFitCheckParams) error {
	n, err := s.queries.MarkFitCheck(ctx, db.MarkFitCheckParams{ID: in.ID, FromStatus: in.From, ToStatus: in.To})
	if err != nil {
		return fmt.Errorf("failed to mark fit check: %w", err)
	}
	if n == 0 {
		return service.ErrFitCheckState
	}
	return nil
}

func fitNotFound(err, notFound error, msg string) error {
	if errors.Is(mapNotFound(err), service.ErrNotFound) {
		return notFound
	}
	return fmt.Errorf("%s: %w", msg, err)
}

func fitPhoto(id, itemID uuid.UUID, pose, key string, created pgtype.Timestamptz) service.FitPhoto {
	return service.FitPhoto{ID: id, ItemID: itemID, Pose: service.FitPose(pose), ImageKey: key, ImageURL: fmt.Sprintf("/images/%s", key), CreatedAt: timeFromTimestamptz(created)}
}

func fitGuide(r db.GetFitGuideRow) service.FitGuide {
	g := service.FitGuide{
		ID:        r.ID,
		Category:  r.Category,
		ItemID:    r.ItemID.UUID,
		Kind:      r.Kind,
		URL:       ptrToString(r.Url),
		ImageKey:  ptrToString(r.ImageKey),
		Title:     r.Title,
		Content:   ptrToString(r.Content),
		CreatedAt: timeFromTimestamptz(r.CreatedAt),
	}
	if g.ImageKey != "" {
		g.ImageURL = fmt.Sprintf("/images/%s", g.ImageKey)
	}
	return g
}

func fitCheck(r db.GetFitCheckRow) (service.FitCheck, error) {
	c := service.FitCheck{
		ID:        r.ID,
		ItemID:    r.ItemID,
		JobID:     r.JobID.UUID,
		Status:    r.Status,
		Level:     levelFromRow(r.Level),
		Verdict:   ptrToString(r.Verdict),
		Tip:       ptrToString(r.Tip),
		CreatedAt: timeFromTimestamptz(r.CreatedAt),
	}
	if r.FinishedAt.Valid {
		t := r.FinishedAt.Time
		c.FinishedAt = &t
	}
	if err := json.Unmarshal(r.Findings, &c.Findings); err != nil {
		return service.FitCheck{}, fmt.Errorf("failed to unmarshal fit findings: %w", err)
	}
	if err := json.Unmarshal(r.Rules, &c.Rules); err != nil {
		return service.FitCheck{}, fmt.Errorf("failed to unmarshal fit rules: %w", err)
	}
	return c, nil
}

func levelFromRow(l *int16) service.FitLevel {
	if l == nil {
		return service.FitNone
	}
	return service.FitLevel(*l)
}

func fitNullUUID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}
