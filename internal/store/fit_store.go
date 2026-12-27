package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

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

type fitRuleTx struct {
	q      *db.Queries
	seeded []uuid.UUID
}

func (t fitRuleTx) ruleID(in service.FitRuleMutation) uuid.UUID {
	if i := slices.IndexFunc(in.Defaults, func(r service.FitRule) bool { return r.ID == in.ID }); i >= 0 && i < len(t.seeded) {
		return t.seeded[i]
	}
	return in.ID
}

func (s *FitStore) mutateFitRules(ctx context.Context, in service.FitRuleMutation, apply func(t fitRuleTx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.LockFitRules(ctx, in.Category); err != nil {
			return fmt.Errorf("failed to lock fit rules: %w", err)
		}
		seeded, err := seedFitRules(ctx, q, in.Category, in.Defaults)
		if err != nil {
			return err
		}
		return apply(fitRuleTx{q: q, seeded: seeded})
	})
}

func seedFitRules(ctx context.Context, q *db.Queries, category string, defaults []service.FitRule) ([]uuid.UUID, error) {
	stats, err := q.FitRuleStats(ctx, category)
	if err != nil {
		return nil, fmt.Errorf("failed to count fit rules: %w", err)
	}
	if stats.N > 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(defaults))
	for i, r := range defaults {
		row, err := q.InsertFitRule(ctx, db.InsertFitRuleParams{
			Category: category, Position: int32(i), Name: r.Name, Rule: r.Rule, //nolint:gosec // defaults are a handful of rules
		})
		if err != nil {
			return nil, fmt.Errorf("failed to seed fit rules: %w", err)
		}
		ids[i] = row.ID
	}
	return ids, nil
}

func (s *FitStore) AddFitRule(ctx context.Context, in service.FitRuleMutation, rule service.FitRule) error {
	return s.mutateFitRules(ctx, in, func(t fitRuleTx) error {
		q := t.q
		stats, err := q.FitRuleStats(ctx, in.Category)
		if err != nil {
			return fmt.Errorf("failed to count fit rules: %w", err)
		}
		if int(stats.N) >= in.Max {
			return service.ErrInvalidFitRules
		}
		if _, err := q.InsertFitRule(ctx, db.InsertFitRuleParams{
			Category: in.Category, Position: stats.NextPosition, Name: rule.Name, Rule: rule.Rule, GuideID: fitNullUUID(rule.GuideID),
		}); err != nil {
			return fmt.Errorf("failed to add fit rule: %w", err)
		}
		return nil
	})
}

func (s *FitStore) UpdateFitRule(ctx context.Context, in service.FitRuleMutation, rule service.FitRule) error {
	return s.mutateFitRules(ctx, in, func(t fitRuleTx) error {
		q, id := t.q, t.ruleID(in)
		n, err := q.UpdateFitRule(ctx, db.UpdateFitRuleParams{ID: id, Category: in.Category, Name: rule.Name, Rule: rule.Rule})
		if err != nil {
			return fmt.Errorf("failed to update fit rule: %w", err)
		}
		if n == 0 {
			return service.ErrFitRuleNotFound
		}
		return nil
	})
}

func (s *FitStore) DeleteFitRule(ctx context.Context, in service.FitRuleMutation) error {
	return s.mutateFitRules(ctx, in, func(t fitRuleTx) error {
		q, id := t.q, t.ruleID(in)
		stats, err := q.FitRuleStats(ctx, in.Category)
		if err != nil {
			return fmt.Errorf("failed to count fit rules: %w", err)
		}
		position, err := q.DeleteFitRule(ctx, db.DeleteFitRuleParams{ID: id, Category: in.Category})
		if err != nil {
			return fitNotFound(err, service.ErrFitRuleNotFound, "failed to delete fit rule")
		}
		if stats.N <= 1 {
			return service.ErrInvalidFitRules
		}
		if err := q.CloseFitRuleGap(ctx, db.CloseFitRuleGapParams{Category: in.Category, Position: position}); err != nil {
			return fmt.Errorf("failed to close fit rule gap: %w", err)
		}
		return nil
	})
}

func (s *FitStore) MoveFitRule(ctx context.Context, in service.FitRuleMutation, delta int) error {
	return s.mutateFitRules(ctx, in, func(t fitRuleTx) error {
		q, id := t.q, t.ruleID(in)
		position, err := q.GetFitRulePosition(ctx, db.GetFitRulePositionParams{ID: id, Category: in.Category})
		if err != nil {
			return fitNotFound(err, service.ErrFitRuleNotFound, "failed to get fit rule")
		}
		stats, err := q.FitRuleStats(ctx, in.Category)
		if err != nil {
			return fmt.Errorf("failed to count fit rules: %w", err)
		}
		target := position + int32(delta) //nolint:gosec // delta is ±1
		if target < 0 || target >= stats.N {
			return nil
		}
		if err := q.SwapFitRulePositions(ctx, db.SwapFitRulePositionsParams{Category: in.Category, A: position, B: target}); err != nil {
			return fmt.Errorf("failed to move fit rule: %w", err)
		}
		return nil
	})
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
	params := db.FinishFitCheckParams{
		ID:       in.ID,
		Status:   in.Status,
		Level:    level,
		Verdict:  nullableText(in.Verdict),
		Tip:      nullableText(in.Tip),
		Findings: data,
	}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		// Serialize fit result writes with cancellation on the parent job row.
		status, err := q.LockFitCheckJob(ctx, in.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		hasJob := err == nil
		if status == db.JobStatusCancelled {
			return service.ErrJobCancelled
		}
		check, err := q.FinishFitCheck(ctx, params)
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrFitCheckState
		}
		if err != nil || in.Status != "done" || !hasJob {
			return err
		}
		_, err = q.MarkJobCompleted(ctx, db.MarkJobCompletedParams{
			ID: check.JobID.UUID, ResourceType: toPtr("item"), ResourceID: uuid.NullUUID{UUID: check.ItemID, Valid: true},
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("failed to finish fit check: %w", err)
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
		Dismissed: r.Dismissed,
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
