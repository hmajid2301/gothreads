package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const (
	TasteProfileRefreshJobKind = "taste_profile.refresh"
	MaxTasteSummaryLen         = 1500
	tasteRefreshHistory        = 1
	tasteRefreshStuckAfter     = 5 * time.Minute
	tasteRefreshFailedMessage  = "AI couldn't refresh your taste right now. Try again in a moment."
	tasteNotEnoughMessage      = "Not enough to go on yet. Swap, skip or rate a few more outfits first."
)

var ErrTasteNotEnoughSignals = errors.New("not enough taste signals")

var tasteRefreshDisclosure = AIDisclosure{
	Summary: "threads reads your swaps, skips and ratings each night",
	Sends: []string{
		"Counts of the pieces you swapped out, outfits you skipped, ratings you gave and outfits you picked, with those pieces' and outfits' names, colours and formality.",
	},
	NotSent: []string{"Photos, your written taste notes, sizes, body measurements, calendar dates and chat messages."},
}

type TasteProfile struct {
	Summary        string
	PendingSummary string
	Facts          TasteFacts
	SignalCount    int
	GeneratedAt    *time.Time
	EditedAt       *time.Time
}

type TastePrompt struct {
	Summary string
	Enabled bool
}

type TasteProfileView struct {
	Profile TasteProfile
	Enabled bool
}

type TastePrompter interface {
	PromptTaste(ctx context.Context) string
}

const tasteSends = "Your taste profile from Your taste, unless Use my taste in suggestions is off in Settings."

type TasteSignalStats struct {
	Count    int
	LatestAt *time.Time
}

type SaveGeneratedTasteInput struct {
	Summary     string
	Facts       TasteFacts
	SignalCount int
	LatestAt    time.Time
}

var ErrTasteSignalsForgotten = errors.New("taste signals were forgotten")

type TasteProfileStore interface {
	GetTasteProfile(ctx context.Context) (TasteProfile, error)
	GetTastePrompt(ctx context.Context) (TastePrompt, error)
	GetTasteSignalStats(ctx context.Context) (TasteSignalStats, error)
	ListTasteSignalData(ctx context.Context) (TasteSignalData, error)
	SaveGeneratedTasteProfile(ctx context.Context, in SaveGeneratedTasteInput) (TasteProfile, error)
	SaveTasteSummary(ctx context.Context, summary string) (TasteProfile, error)
	AcceptPendingTasteSummary(ctx context.Context) (bool, error)
	DismissPendingTasteSummary(ctx context.Context) (bool, error)
	ForgetTaste(ctx context.Context) error
}

type TasteSummarizer interface {
	SummarizeTaste(ctx context.Context, in ai.TasteSummaryInput) ([]string, error)
}

type TasteJobStore interface {
	jobLifecycleStore
}

type EnqueueTasteRefreshInput struct {
	Job CreateJobInput
}

type TasteRefreshDispatcher interface {
	EnqueueTasteRefresh(ctx context.Context, in EnqueueTasteRefreshInput) (JobSnapshot, error)
}

type TasteProfileServiceInput struct {
	Store      TasteProfileStore
	Summarizer TasteSummarizer
	Jobs       TasteJobStore
	Dispatcher TasteRefreshDispatcher
	Logger     *slog.Logger
	Now        func() time.Time
}

type TasteProfileService struct {
	store      TasteProfileStore
	summarizer TasteSummarizer
	jobs       TasteJobStore
	dispatcher TasteRefreshDispatcher
	logger     *slog.Logger
	now        func() time.Time
}

func NewTasteProfileService(in TasteProfileServiceInput) *TasteProfileService {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	logger := in.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &TasteProfileService{store: in.Store, summarizer: in.Summarizer, jobs: in.Jobs, dispatcher: in.Dispatcher, logger: logger, now: now}
}

func (s *TasteProfileService) PromptTaste(ctx context.Context) string {
	prompt, err := s.store.GetTastePrompt(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "taste profile for prompt unavailable", slog.Any("error", err))
		return ""
	}
	if !prompt.Enabled {
		return ""
	}
	return strings.TrimSpace(prompt.Summary)
}

func (s *TasteProfileService) Profile(ctx context.Context) (TasteProfileView, error) {
	profile, err := s.store.GetTasteProfile(ctx)
	if err != nil {
		return TasteProfileView{}, fmt.Errorf("failed to get taste profile: %w", err)
	}
	prompt, err := s.store.GetTastePrompt(ctx)
	if err != nil {
		return TasteProfileView{}, fmt.Errorf("failed to get taste setting: %w", err)
	}
	return TasteProfileView{Profile: profile, Enabled: prompt.Enabled}, nil
}

func promptTaste(ctx context.Context, taste TastePrompter) string {
	if taste == nil {
		return ""
	}
	return taste.PromptTaste(ctx)
}

type TasteRefreshState struct {
	Running   bool
	Failed    string
	StartedAt time.Time
}

type TastePage struct {
	Profile TasteProfile
	Refresh TasteRefreshState
}

func (s *TasteProfileService) Page(ctx context.Context, userID uuid.UUID) (TastePage, error) {
	profile, err := s.store.GetTasteProfile(ctx)
	if err != nil {
		return TastePage{}, err
	}
	latest, err := s.latestRefresh(ctx, userID)
	if err != nil {
		return TastePage{}, err
	}
	return TastePage{Profile: profile, Refresh: s.refreshState(latest, profile)}, nil
}

func (s *TasteProfileService) RefreshState(ctx context.Context, userID uuid.UUID) (TasteRefreshState, error) {
	page, err := s.Page(ctx, userID)
	if err != nil {
		return TasteRefreshState{}, err
	}
	return page.Refresh, nil
}

func (s *TasteProfileService) latestRefresh(ctx context.Context, userID uuid.UUID) (*JobSnapshot, error) {
	rows, err := newJobWorkflow(s.jobs).listRecentByKind(ctx, userID, TasteProfileRefreshJobKind, tasteRefreshHistory)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (s *TasteProfileService) refreshState(latest *JobSnapshot, profile TasteProfile) TasteRefreshState {
	if latest == nil || jobDismissed(latest.Payload) {
		return TasteRefreshState{}
	}
	switch latest.Status {
	case JobStatusCompleted:
		return TasteRefreshState{}
	case JobStatusFailed:
		if profile.GeneratedAt != nil && !latest.UpdatedAt.After(*profile.GeneratedAt) {
			return TasteRefreshState{}
		}
		if latest.ErrorMessage == "" {
			return TasteRefreshState{Failed: tasteRefreshFailedMessage}
		}
		return TasteRefreshState{Failed: latest.ErrorMessage}
	}
	if s.now().Sub(latest.CreatedAt) > tasteRefreshStuckAfter {
		return TasteRefreshState{Failed: tasteRefreshFailedMessage}
	}
	return TasteRefreshState{Running: true, StartedAt: latest.CreatedAt}
}

func (s *TasteProfileService) Refresh(ctx context.Context, force bool) (bool, error) {
	stats, err := s.store.GetTasteSignalStats(ctx)
	if err != nil {
		return false, err
	}
	if stats.Count == 0 {
		return false, notEnough(force)
	}
	if !force {
		profile, err := s.store.GetTasteProfile(ctx)
		if err != nil {
			return false, err
		}
		if !tasteSignalsChanged(stats, profile) {
			return false, nil
		}
	}
	data, err := s.store.ListTasteSignalData(ctx)
	if err != nil {
		return false, err
	}
	facts := AggregateTaste(data)
	if len(data.Signals) == 0 || facts.Empty() {
		return false, notEnough(force)
	}
	bullets, err := s.summarizer.SummarizeTaste(ctx, ai.TasteSummaryInput{Facts: facts.Lines()})
	if err != nil {
		return false, fmt.Errorf("failed to refresh taste profile: %w", err)
	}
	_, err = s.store.SaveGeneratedTasteProfile(ctx, SaveGeneratedTasteInput{
		Summary:     TasteSummary(bullets),
		Facts:       facts,
		SignalCount: len(data.Signals),
		LatestAt:    data.Signals[len(data.Signals)-1].CreatedAt,
	})
	if errors.Is(err, ErrTasteSignalsForgotten) {
		return false, notEnough(force)
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// SignalCount comes from the snapshot the summary was built from, so a signal
// recorded while the AI call was running changes the count even though its
// created_at is older than generated_at.
func tasteSignalsChanged(stats TasteSignalStats, profile TasteProfile) bool {
	if profile.GeneratedAt == nil || stats.Count != profile.SignalCount {
		return true
	}
	return stats.LatestAt != nil && stats.LatestAt.After(*profile.GeneratedAt)
}

func jobDismissed(payload []byte) bool {
	var p struct {
		Dismissed bool `json:"ai_dismissed"`
	}
	return json.Unmarshal(payload, &p) == nil && p.Dismissed
}

func notEnough(force bool) error {
	if force {
		return ErrTasteNotEnoughSignals
	}
	return nil
}

func (s *TasteProfileService) EnqueueRefresh(ctx context.Context, userID uuid.UUID) error {
	page, err := s.Page(ctx, userID)
	if err != nil {
		return err
	}
	if page.Refresh.Running {
		return nil
	}
	stats, err := s.store.GetTasteSignalStats(ctx)
	if err != nil {
		return err
	}
	if stats.Count == 0 {
		return ErrTasteNotEnoughSignals
	}
	if _, err := s.dispatcher.EnqueueTasteRefresh(ctx, EnqueueTasteRefreshInput{
		Job: CreateJobInput{UserID: userID, Label: "taste", Payload: []byte("{}")},
	}); err != nil {
		return fmt.Errorf("failed to enqueue taste refresh: %w", err)
	}
	return nil
}

func (s *TasteProfileService) ProcessRefreshJob(ctx context.Context, jobID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark taste refresh processing: %w", err)
	}
	failWith := func(message string) {
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, _ = workflow.markFailed(statusCtx, jobID, message)
	}

	_, err = s.Refresh(ctx, true)
	if errors.Is(err, ErrTasteNotEnoughSignals) {
		failWith(tasteNotEnoughMessage)
		return nil
	}
	if err != nil {
		failWith(tasteRefreshFailedMessage)
		return err
	}
	if err := workflow.markCompleted(ctx, jobID, []byte("{}"), "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark taste refresh completed: %w", err)
	}
	return nil
}

func (s *TasteProfileService) SaveSummary(ctx context.Context, summary string) (TasteProfile, error) {
	return s.store.SaveTasteSummary(ctx, NormalizeTasteSummary(summary))
}

func (s *TasteProfileService) AcceptPending(ctx context.Context) error {
	_, err := s.store.AcceptPendingTasteSummary(ctx)
	return err
}

func (s *TasteProfileService) DismissPending(ctx context.Context) error {
	_, err := s.store.DismissPendingTasteSummary(ctx)
	return err
}

func (s *TasteProfileService) Forget(ctx context.Context) error {
	return s.store.ForgetTaste(ctx)
}

func TasteSummary(bullets []string) string {
	lines := make([]string, 0, len(bullets))
	for _, b := range bullets {
		if b = strings.TrimSpace(b); b != "" {
			lines = append(lines, fmt.Sprintf("- %s", b))
		}
	}
	return strings.Join(lines, "\n")
}

func NormalizeTasteSummary(summary string) string {
	raw := strings.Split(strings.ReplaceAll(summary, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func TasteBullets(summary string) []string {
	var bullets []string
	for _, line := range strings.Split(summary, "\n") {
		if line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-•*")); line != "" {
			bullets = append(bullets, line)
		}
	}
	return bullets
}
