package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const (
	ItemFitJobKind  = "item.fit"
	FitRulesJobKind = "fit.rules"

	fitCheckFailed = "Couldn't check the fit right now. Try again in a moment."
	fitRulesFailed = "Couldn't suggest rules from this guide right now."
)

type FitAnalyzer interface {
	CheckFit(ctx context.Context, in ai.CheckFitInput) (ai.CheckFitResult, error)
	SuggestFitRules(ctx context.Context, in ai.SuggestFitRulesInput) ([]ai.FitRuleSuggestion, error)
}

type FitJobs interface {
	jobLifecycleStore
	GetJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
}

type EnqueueItemFitInput struct {
	Job     CreateJobInput
	CheckID uuid.UUID
	ItemID  uuid.UUID
	Rules   []FitRule
}

type EnqueueFitRulesInput struct {
	Job      CreateJobInput
	GuideID  uuid.UUID
	Category string
}

type FitJobDispatcher interface {
	EnqueueItemFit(ctx context.Context, in EnqueueItemFitInput) (FitCheck, error)
	EnqueueFitRules(ctx context.Context, in EnqueueFitRulesInput) (JobSnapshot, error)
}

func (s *FitService) StartCheck(ctx context.Context, userID, itemID uuid.UUID) (FitCheck, error) {
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		return FitCheck{}, err
	}
	photos, err := s.store.ListFitPhotos(ctx, itemID)
	if err != nil {
		return FitCheck{}, fmt.Errorf("failed to list fit photos: %w", err)
	}
	if len(photos) == 0 {
		return FitCheck{}, ErrFitPhotosRequired
	}
	rules, err := s.ListRules(ctx, item.Category)
	if err != nil {
		return FitCheck{}, err
	}

	checkID := uuid.Must(uuid.NewV7())
	check, err := s.dispatcher.EnqueueItemFit(ctx, EnqueueItemFitInput{
		Job:     CreateJobInput{UserID: userID, Label: "Fit check", Payload: []byte(`{}`)},
		CheckID: checkID,
		ItemID:  itemID,
		Rules:   rules,
	})
	if err != nil {
		if errors.Is(err, ErrJobDispatchCommitUnknown) {
			return FitCheck{ID: checkID, ItemID: itemID}, fmt.Errorf("failed to start fit check: %w", err)
		}
		return FitCheck{}, fmt.Errorf("failed to start fit check: %w", err)
	}
	return check, nil
}

func (s *FitService) ProcessItemFitJob(ctx context.Context, jobID, checkID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) || aiJobCancelled(ctx, err) {
			return aiJobCancellationResult(err)
		}
		return fmt.Errorf("failed to mark fit check job processing: %w", err)
	}

	check, err := s.store.GetFitCheck(ctx, checkID)
	if aiJobCancelled(ctx, err) {
		return aiJobCancellationResult(err)
	}
	if err != nil {
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, failedErr := workflow.markFailed(statusCtx, jobID, fitCheckFailed)
		if errors.Is(err, ErrFitCheckNotFound) || aiJobCancelled(ctx, failedErr) {
			return aiJobCancellationResult(failedErr)
		}
		return fmt.Errorf("failed to get fit check: %w", err)
	}
	if check.Status != "pending" {
		err := workflow.markCompleted(ctx, jobID, nil, "item", check.ItemID)
		if aiJobCancelled(ctx, err) {
			return aiJobCancellationResult(err)
		}
		return err
	}

	defer func() {
		if aiJobCancelled(ctx, err) {
			err = aiJobCancellationResult(err)
			return
		}
		if err != nil {
			statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			finishErr := s.store.FinishFitCheck(statusCtx, FinishFitCheckParams{ID: checkID, Status: "failed"})
			if aiJobCancelled(ctx, finishErr) {
				err = aiJobCancellationResult(finishErr)
				return
			}
			if finishErr != nil && !errors.Is(finishErr, ErrFitCheckState) {
				s.logger.WarnContext(ctx, "failed to mark fit check failed", slog.Any("error", finishErr))
			}
			_, failedErr := workflow.markFailed(statusCtx, jobID, fitCheckFailed)
			if errors.Is(err, ErrItemNotFound) || aiJobCancelled(ctx, failedErr) {
				err = aiJobCancellationResult(failedErr)
			}
		}
	}()

	in, err := s.checkFitInput(ctx, check)
	if err != nil {
		return err
	}
	res, err := s.analyzer.CheckFit(ctx, in)
	if err != nil {
		return fmt.Errorf("failed to check fit: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	findings := make([]FitFinding, len(res.Findings))
	for i, f := range res.Findings {
		findings[i] = FitFinding{Rule: f.Rule, Status: f.Status, Direction: f.Direction, Note: f.Note, Pose: FitPose(f.Pose), X: f.X, Y: f.Y}
	}
	if err := s.store.FinishFitCheck(ctx, FinishFitCheckParams{
		ID: checkID, Status: "done", Level: FitLevel(res.Level), Verdict: res.Verdict, Tip: res.Tip, Findings: findings,
	}); err != nil {
		return fmt.Errorf("failed to finish fit check: %w", err)
	}
	return nil
}

var itemFitDisclosure = AIDisclosure{
	Sends: []string{
		"This item’s name, category and size; fit rules and saved text from linked guides.",
		fmt.Sprintf("Up to %d fit photos uploaded for this item, one per pose.", len(FitPoses)),
	},
	NotSent:   []string{"Guide photos, wardrobe covers, outfit photos and calendar photos."},
	MaxPhotos: len(FitPoses),
}

func (s *FitService) checkFitInput(ctx context.Context, check FitCheck) (ai.CheckFitInput, error) {
	item, err := s.items.GetItem(ctx, check.ItemID)
	if err != nil {
		return ai.CheckFitInput{}, err
	}
	photos, err := s.store.ListFitPhotos(ctx, item.ID)
	if err != nil {
		return ai.CheckFitInput{}, fmt.Errorf("failed to list fit photos: %w", err)
	}
	if len(photos) == 0 {
		return ai.CheckFitInput{}, ErrFitPhotosRequired
	}
	in := ai.CheckFitInput{Category: item.Category, ItemName: item.Name, Size: item.Size.Label()}
	for _, r := range check.Rules {
		in.Rules = append(in.Rules, ai.FitRuleInput{Name: r.Name, Rule: r.Rule})
	}
	for _, p := range photos {
		data, contentType, err := s.images.GetImage(ctx, p.ImageKey)
		if err != nil {
			return ai.CheckFitInput{}, fmt.Errorf("failed to read fit photo: %w", err)
		}
		in.Photos = append(in.Photos, ai.FitPhotoInput{Pose: string(p.Pose), Base64: base64.StdEncoding.EncodeToString(data), ContentType: contentType})
	}
	guides, err := s.store.ListFitGuides(ctx, item.Category, item.ID)
	if err != nil {
		return ai.CheckFitInput{}, fmt.Errorf("failed to list fit guides: %w", err)
	}
	for _, g := range guides {
		if g.Kind == fitGuideKindLink && g.Content != "" {
			in.Guides = append(in.Guides, fmt.Sprintf("%s: %s", g.Title, g.Content))
		}
	}
	return in, nil
}

func (s *FitService) StartRuleSuggestions(ctx context.Context, userID, guideID uuid.UUID) (uuid.UUID, error) {
	guide, err := s.store.GetFitGuide(ctx, guideID)
	if err != nil {
		return uuid.Nil, err
	}
	job, err := s.dispatcher.EnqueueFitRules(ctx, EnqueueFitRulesInput{
		Job:      CreateJobInput{UserID: userID, Label: "Fit rule ideas", Payload: []byte(`{}`)},
		GuideID:  guideID,
		Category: guide.Category,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to enqueue fit rule suggestions: %w", err)
	}
	return job.ID, nil
}

type FitRulesJobInput struct {
	JobID    uuid.UUID
	GuideID  uuid.UUID
	Category string
}

type fitRulesResult struct {
	Suggestions []ai.FitRuleSuggestion `json:"suggestions"`
}

func (s *FitService) ProcessFitRulesJob(ctx context.Context, in FitRulesJobInput) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, in.JobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark fit rules job processing: %w", err)
	}
	defer func() {
		if err != nil {
			_, _ = workflow.markFailed(ctx, in.JobID, fitRulesFailed)
		}
	}()

	guide, err := s.store.GetFitGuide(ctx, in.GuideID)
	if err != nil {
		return fmt.Errorf("failed to get fit guide: %w", err)
	}
	rules, err := s.ListRules(ctx, in.Category)
	if err != nil {
		return err
	}
	req := ai.SuggestFitRulesInput{Category: in.Category, Text: guide.Content}
	for _, r := range rules {
		req.Existing = append(req.Existing, ai.FitRuleInput{Name: r.Name, Rule: r.Rule})
	}
	if guide.Kind == fitGuideKindPhoto {
		data, contentType, err := s.images.GetImage(ctx, guide.ImageKey)
		if err != nil {
			return fmt.Errorf("failed to read guide photo: %w", err)
		}
		req.ImageBase64 = base64.StdEncoding.EncodeToString(data)
		req.ContentType = contentType
	}
	suggestions, err := s.analyzer.SuggestFitRules(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to suggest fit rules: %w", err)
	}
	result, err := json.Marshal(fitRulesResult{Suggestions: suggestions})
	if err != nil {
		return fmt.Errorf("failed to marshal fit rule suggestions: %w", err)
	}
	if err := workflow.markCompleted(ctx, in.JobID, result, "fit_guide", in.GuideID); err != nil {
		return fmt.Errorf("failed to mark fit rules job completed: %w", err)
	}
	return nil
}

func (s *FitService) RuleSuggestions(ctx context.Context, userID, jobID uuid.UUID) (string, []ai.FitRuleSuggestion, error) {
	job, err := s.jobs.GetJob(ctx, userID, jobID)
	if err != nil {
		return "", nil, fmt.Errorf("failed to get fit rules job: %w", err)
	}
	if job.Status != JobStatusCompleted || len(job.Result) == 0 {
		return job.Status, nil, nil
	}
	var res fitRulesResult
	if err := json.Unmarshal(job.Result, &res); err != nil {
		return "", nil, fmt.Errorf("failed to read fit rule suggestions: %w", err)
	}
	return job.Status, res.Suggestions, nil
}

func (s *FitService) GetCheck(ctx context.Context, itemID, checkID uuid.UUID) (FitCheck, error) {
	check, err := s.store.GetFitCheck(ctx, checkID)
	if err != nil {
		return FitCheck{}, err
	}
	if check.ItemID != itemID || check.Dismissed {
		return FitCheck{}, ErrFitCheckNotFound
	}
	return check, nil
}

type SaveCheckInput struct {
	ItemID  uuid.UUID
	CheckID uuid.UUID
	Level   FitLevel
}

func (s *FitService) SaveCheck(ctx context.Context, in SaveCheckInput) (Item, error) {
	if !in.Level.Valid() {
		return Item{}, ErrInvalidFitLevel
	}
	check, err := s.GetCheck(ctx, in.ItemID, in.CheckID)
	if err != nil {
		return Item{}, err
	}
	setBy := FitSetByYou
	if in.Level == check.Level {
		setBy = FitSetByAI
	}
	if err := s.store.SaveFitCheck(ctx, SetItemFitParams{ItemID: in.ItemID, Level: in.Level, SetBy: setBy, CheckID: check.ID}); err != nil {
		return Item{}, err
	}
	return s.items.GetItem(ctx, in.ItemID)
}

func (s *FitService) DiscardCheck(ctx context.Context, itemID, checkID uuid.UUID) error {
	check, err := s.GetCheck(ctx, itemID, checkID)
	if err != nil {
		return err
	}
	return s.store.MarkFitCheck(ctx, MarkFitCheckParams{ID: check.ID, From: []string{"done", "failed"}, To: "discarded"})
}
