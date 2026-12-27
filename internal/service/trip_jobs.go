package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service/ai"
)

const TripSuggestJobKind = "trip.suggest"

var (
	ErrTripDraftNotReady  = errors.New("trip draft is not ready")
	ErrTripDraftFailed    = errors.New("trip draft generation failed")
	ErrNoTripDraftChanges = errors.New("trip draft has no applicable changes")
)

type TripDraftDispatcher interface {
	EnqueueTripSuggest(context.Context, EnqueueTripSuggestInput) (JobSnapshot, error)
}

type TripSuggester interface {
	SuggestTrip(context.Context, ai.SuggestTripInput) (ai.TripSuggestion, error)
}

type EnqueueTripSuggestInput struct{ Job CreateJobInput }

type ApplyTripDraftInput struct {
	TripPlanEdit
	Plan            TripDraftPlan
	Days            []TripDay
	ReplaceOccupied bool
}

type TripDraftPlan struct {
	Days   []TripDay              `json:"days"`
	Extras map[uuid.UUID]struct{} `json:"extras"`
}

func (trip Trip) DraftPlan() TripDraftPlan {
	plan := TripDraftPlan{Days: trip.Days, Extras: make(map[uuid.UUID]struct{})}
	for _, piece := range trip.Pieces {
		if piece.Extra {
			plan.Extras[piece.Item.ID] = struct{}{}
		}
	}
	return plan
}

func (plan TripDraftPlan) Equal(other TripDraftPlan) bool {
	return maps.Equal(plan.Extras, other.Extras) && slices.EqualFunc(plan.Days, other.Days, func(a, b TripDay) bool {
		return a.Date.Equal(b.Date) && a.Title == b.Title && slices.Equal(a.ItemIDs, b.ItemIDs) &&
			a.Proposed == b.Proposed && a.OutfitID == b.OutfitID && a.Status == b.Status
	})
}

type TripDraftPreview struct {
	Status        string
	Days, Changes []TripDay
	Notes         string
	Packing       Packing
	ItemNames     map[uuid.UUID]string
	LeftOut       []TripLeftOut
}

const (
	TripLeftOutFit  = "fit"
	TripLeftOutAway = "away"
)

type TripLeftOut struct {
	ItemID   uuid.UUID `json:"item_id"`
	Name     string    `json:"name"`
	Level    FitLevel  `json:"level"`
	Reason   string    `json:"reason,omitempty"`
	AtRepair bool      `json:"at_repair,omitempty"`
}

func (s *TripService) WithDrafts(jobs jobLifecycleStore, dispatcher TripDraftDispatcher, suggester TripSuggester) *TripService {
	s.jobs, s.draftDispatcher, s.suggester = jobs, dispatcher, suggester
	return s
}

func (s *TripService) WithMinFit(r MinFitReader) *TripService {
	s.minFit = r
	return s
}

func (s *TripService) minimumFit(ctx context.Context) FitLevel {
	if s.minFit == nil {
		return FitNone
	}
	level, err := s.minFit.MinFit(ctx)
	if err != nil {
		s.log().WarnContext(ctx, "failed to read minimum fit", slog.Any("error", err))
		return FitNone
	}
	return level
}

func (s *TripService) log() *slog.Logger {
	if s.logger == nil {
		return slog.Default()
	}
	return s.logger
}

func (s *TripService) WithTaste(taste TastePrompter) *TripService {
	s.taste = taste
	return s
}

func (s *TripService) WithClock(now func() time.Time) *TripService {
	s.now = now
	return s
}

func (s *TripService) today(ctx context.Context) time.Time {
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	return clock.TodayAt(now(), clock.Location(ctx))
}

type tripWardrobeRule struct {
	minimum       FitLevel
	depart, today time.Time
}

func (s *TripService) wardrobeRule(ctx context.Context, trip Trip) tripWardrobeRule {
	return tripWardrobeRule{minimum: s.minimumFit(ctx), depart: trip.Settings.Depart, today: s.today(ctx)}
}

func splitTripWardrobe(items []Item, rule tripWardrobeRule) ([]Item, []TripLeftOut) {
	kept := make([]Item, 0, len(items))
	var left []TripLeftOut
	for _, item := range items {
		switch {
		case ItemBelowMinFit(item, rule.minimum):
			left = append(left, TripLeftOut{ItemID: item.ID, Name: item.Name, Level: item.Fit.Level, Reason: TripLeftOutFit})
		case Unavailable(item, rule.depart, rule.today):
			left = append(left, TripLeftOut{ItemID: item.ID, Name: item.Name, Reason: TripLeftOutAway, AtRepair: AwayForRepair(item, rule.depart, rule.today)})
		default:
			kept = append(kept, item)
		}
	}
	return kept, left
}

func (s *TripService) EnqueueDraft(ctx context.Context, owner, tripID uuid.UUID) (uuid.UUID, error) {
	trip, err := s.Get(ctx, owner, tripID)
	if err != nil {
		return uuid.Nil, err
	}
	state, err := json.Marshal(jobpayloads.TripSuggestState{TripID: tripID, PlanVersion: trip.PlanVersion})
	if err != nil {
		return uuid.Nil, err
	}
	job, err := s.draftDispatcher.EnqueueTripSuggest(ctx, EnqueueTripSuggestInput{
		Job: CreateJobInput{UserID: owner, Label: "Trip outfit draft", Payload: state},
	})
	if err != nil {
		return uuid.Nil, errors.Join(ErrTripDraftFailed, err)
	}
	return job.ID, nil
}

func (s *TripService) ProcessSuggestTripJob(ctx context.Context, jobID uuid.UUID) (err error) {
	owner := identity.GetFromContext(ctx).UserID
	job, err := s.store.GetTripDraftJob(ctx, owner, jobID)
	if err != nil {
		return err
	}
	if job.Status == JobStatusCompleted {
		return nil
	}
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return err
	}
	defer func() {
		if err != nil {
			statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_, _ = workflow.markFailed(statusCtx, jobID, "Could not generate a usable trip draft. Try again.")
		}
	}()
	var state jobpayloads.TripSuggestState
	if json.Unmarshal(job.Payload, &state) != nil {
		return ErrTripDraftFailed
	}
	trip, err := s.tripAtDraftVersion(ctx, owner, state)
	if err != nil {
		return err
	}
	wardrobe, err := s.store.ListTripDraftWardrobe(ctx, owner)
	if err != nil {
		return err
	}
	rule := s.wardrobeRule(ctx, trip)
	wardrobe, leftOut := splitTripWardrobe(wardrobe, rule)
	if len(wardrobe) == 0 {
		return ErrTripDraftFailed
	}
	input := tripSuggestionInput(trip, wardrobe)
	input.Taste = promptTaste(ctx, s.taste)
	suggestion, err := s.suggester.SuggestTrip(ctx, input)
	if err != nil {
		return ErrTripDraftFailed
	}
	plan := trip.DraftPlan()
	live, err := s.tripAtDraftVersion(ctx, owner, state)
	if err != nil {
		return err
	}
	if !plan.Equal(live.DraftPlan()) {
		return ErrTripConflict
	}
	current, err := s.store.ListTripDraftWardrobe(ctx, owner)
	if err != nil {
		return err
	}
	allowed := tripDraftItems(wardrobe)
	current, _ = splitTripWardrobe(current, rule)
	current = slices.DeleteFunc(current, func(item Item) bool { _, sent := allowed[item.ID]; return !sent })
	days := validateTripDraft(trip, suggestion.Days, tripDraftItems(current))
	if dropped := len(suggestion.Days) - len(days); dropped > 0 {
		s.log().WarnContext(ctx, "trip draft dropped invalid days", slog.String("trip_id", trip.ID.String()), slog.Int("proposed", len(suggestion.Days)), slog.Int("dropped", dropped))
	}
	if len(days) == 0 {
		return ErrTripDraftFailed
	}
	draft := tripDraftResult{Plan: &plan, Days: days, Notes: shortTripDraftText(suggestion.Notes, 280), LeftOut: leftOut}
	attempt := s.reviewTrip(ctx, tripReviewRequest{Owner: owner, Trip: live, Days: days, Wardrobe: current, Notes: draft.Notes})
	if attempt.attempted {
		live, err = s.tripAtDraftVersion(ctx, owner, state)
		if err != nil {
			return err
		}
		if !plan.Equal(live.DraftPlan()) {
			return ErrTripConflict
		}
		current, err = s.store.ListTripDraftWardrobe(ctx, owner)
		if err != nil {
			return err
		}
		current, _ = splitTripWardrobe(current, rule)
		current = slices.DeleteFunc(current, func(item Item) bool { _, sent := allowed[item.ID]; return !sent })
		eligible := tripDraftItems(current)
		for _, day := range days {
			for _, id := range day.ItemIDs {
				if _, ok := eligible[id]; !ok {
					return ErrTripConflict
				}
			}
		}
		photoSetUnchanged := true
		for id, key := range attempt.pictured {
			if itemCoverKey(eligible[id], owner) != key {
				photoSetUnchanged = false
				break
			}
		}
		if photoSetUnchanged {
			in := tripReviewValidation{Original: attempt.original, Proposed: attempt.proposed.Days, Allowed: eligible, Pictured: attempt.pictured}
			if reviewed, ok := validateTripReview(live, in); ok {
				draft = applyTripReview(draft, reviewed, attempt.proposed.Notes)
			}
		}
	}
	result, err := json.Marshal(draft)
	if err != nil {
		return ErrTripDraftFailed
	}
	if err := workflow.markCompleted(ctx, jobID, result, "trip", trip.ID); err != nil {
		return ErrTripDraftFailed
	}
	return nil
}

func (s *TripService) tripAtDraftVersion(ctx context.Context, owner uuid.UUID, state jobpayloads.TripSuggestState) (Trip, error) {
	trip, err := s.Get(ctx, owner, state.TripID)
	if err == nil && trip.PlanVersion != state.PlanVersion {
		return Trip{}, ErrTripConflict
	}
	return trip, err
}

type tripDraftResult struct {
	Plan    *TripDraftPlan `json:"plan"`
	Days    []TripDay      `json:"days"`
	Notes   string         `json:"notes,omitempty"`
	LeftOut []TripLeftOut  `json:"left_out,omitempty"`
}

func (s *TripService) loadTripDraft(ctx context.Context, owner, tripID, jobID uuid.UUID) (Trip, JobSnapshot, error) {
	job, err := s.store.GetTripDraftJob(ctx, owner, jobID)
	if err != nil {
		return Trip{}, JobSnapshot{}, err
	}
	var state jobpayloads.TripSuggestState
	if json.Unmarshal(job.Payload, &state) != nil || state.TripID != tripID {
		return Trip{}, JobSnapshot{}, ErrNotFound
	}
	trip, err := s.tripAtDraftVersion(ctx, owner, state)
	return trip, job, err
}

func (s *TripService) GetDraft(ctx context.Context, owner, tripID, jobID uuid.UUID, replaceOccupied bool) (TripDraftPreview, error) {
	trip, job, err := s.loadTripDraft(ctx, owner, tripID, jobID)
	if err != nil {
		return TripDraftPreview{}, err
	}
	if job.Status != JobStatusCompleted {
		return TripDraftPreview{Status: job.Status}, nil
	}
	result, err := readTripDraftResult(job)
	if err != nil {
		return TripDraftPreview{}, err
	}
	if !result.Plan.Equal(trip.DraftPlan()) {
		return TripDraftPreview{}, ErrTripConflict
	}
	wardrobe, err := s.store.ListTripDraftWardrobe(ctx, owner)
	if err != nil {
		return TripDraftPreview{}, err
	}
	items := tripDraftItems(wardrobe)
	for _, day := range result.Days {
		for _, id := range day.ItemIDs {
			if _, ok := items[id]; !ok {
				return TripDraftPreview{}, ErrTripConflict
			}
		}
	}
	preview := projectTripDraft(trip, result.Days, wardrobe, replaceOccupied)
	preview.Status, preview.Notes, preview.LeftOut = job.Status, result.Notes, result.LeftOut
	return preview, nil
}

func (s *TripService) ApplyDraft(ctx context.Context, owner, tripID, jobID uuid.UUID, replaceOccupied bool) (Trip, error) {
	trip, job, err := s.loadTripDraft(ctx, owner, tripID, jobID)
	if err != nil {
		return Trip{}, err
	}
	result, err := readTripDraftResult(job)
	if err != nil {
		return Trip{}, err
	}
	return s.store.ApplyTripDraft(ctx, ApplyTripDraftInput{
		TripPlanEdit: TripPlanEdit{Owner: owner, TripID: tripID, ExpectedVersion: trip.PlanVersion},
		Plan:         *result.Plan, Days: result.Days, ReplaceOccupied: replaceOccupied,
	})
}

func readTripDraftResult(job JobSnapshot) (tripDraftResult, error) {
	if job.Status != JobStatusCompleted {
		return tripDraftResult{}, ErrTripDraftNotReady
	}
	var result tripDraftResult
	if json.Unmarshal(job.Result, &result) != nil || len(result.Days) == 0 {
		return tripDraftResult{}, ErrTripDraftFailed
	}
	if result.Plan == nil {
		return tripDraftResult{}, ErrTripConflict
	}
	return result, nil
}

func tripSuggestionInput(trip Trip, wardrobe []Item) ai.SuggestTripInput {
	settings := trip.Settings
	input := ai.SuggestTripInput{Destination: settings.Destination, Depart: settings.Depart.Format(time.DateOnly), Return: settings.Return.Format(time.DateOnly), Preferences: settings.Prompt, Bag: string(settings.Bag), ShoeCap: settings.EffectiveShoeCap()}
	for _, item := range wardrobe {
		input.Wardrobe = append(input.Wardrobe, ai.TripWardrobeItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, Color: item.Color})
	}
	for _, day := range trip.Days {
		if len(day.ItemIDs) == 0 {
			continue
		}
		look := ai.TripSuggestionDay{Date: day.Date.Format(time.DateOnly), Title: day.Title}
		for _, id := range day.ItemIDs {
			look.ItemIDs = append(look.ItemIDs, id.String())
		}
		input.CurrentLooks = append(input.CurrentLooks, look)
	}
	for _, piece := range trip.Pieces {
		if piece.Extra {
			input.Extras = append(input.Extras, piece.Item.ID.String())
		}
	}
	return input
}

func tripDraftItems(wardrobe []Item) map[uuid.UUID]Item {
	items := make(map[uuid.UUID]Item, len(wardrobe))
	for _, item := range wardrobe {
		items[item.ID] = item
	}
	return items
}

func validateTripDraft(trip Trip, proposed []ai.TripSuggestionDay, allowed map[uuid.UUID]Item) []TripDay {
	var days []TripDay
	seen := make(map[time.Time]bool)
	// The first usable look for each date wins; discard an entire day if any ID is invalid.
	for _, look := range proposed {
		date, err := time.Parse(time.DateOnly, look.Date)
		if err != nil || date.Before(trip.Settings.Depart) || date.After(trip.Settings.Return) || seen[date] || len(look.ItemIDs) == 0 {
			continue
		}
		ids := make([]uuid.UUID, 0, len(look.ItemIDs))
		used := make(map[uuid.UUID]bool)
		for _, raw := range look.ItemIDs {
			id, err := uuid.FromString(raw)
			if _, owned := allowed[id]; err != nil || !owned {
				ids = nil
				break
			}
			if !used[id] {
				ids = append(ids, id)
				used[id] = true
			}
		}
		if len(ids) == 0 {
			continue
		}
		seen[date] = true
		days = append(days, TripDay{Date: date, Title: shortTripDraftText(look.Title, 80), ItemIDs: ids})
	}
	slices.SortFunc(days, func(a, b TripDay) int { return a.Date.Compare(b.Date) })
	return days
}

func shortTripDraftText(text string, limit int) string {
	chars := []rune(strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)), " "))
	return string(chars[:min(len(chars), limit)])
}

func projectTripDraft(trip Trip, days []TripDay, wardrobe []Item, replaceOccupied bool) TripDraftPreview {
	preview := TripDraftPreview{Days: days, ItemNames: make(map[uuid.UUID]string)}
	projected := trip
	projected.Days = slices.Clone(trip.Days)
	projected.Pieces = slices.Clone(trip.Pieces)
	positions := make(map[time.Time]int, len(trip.Days))
	for i, day := range projected.Days {
		positions[day.Date] = i
	}
	items := tripDraftItems(wardrobe)
	have := make(map[uuid.UUID]bool, len(trip.Pieces))
	for _, piece := range trip.Pieces {
		have[piece.Item.ID] = true
	}
	for _, day := range days {
		for _, id := range day.ItemIDs {
			preview.ItemNames[id] = items[id].Name
		}
		day.Proposed = true
		if i, exists := positions[day.Date]; exists {
			if projected.Days[i].OutfitID != uuid.Nil || (!replaceOccupied && len(projected.Days[i].ItemIDs) > 0) {
				continue
			}
			projected.Days[i] = day
		} else {
			projected.Days = append(projected.Days, day)
		}
		preview.Changes = append(preview.Changes, day)
		for _, id := range day.ItemIDs {
			if !have[id] {
				projected.Pieces = append(projected.Pieces, TripPiece{Item: items[id]})
				have[id] = true
			}
		}
	}
	preview.Packing = BuildPacking(projected)
	return preview
}
