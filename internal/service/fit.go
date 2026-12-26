package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
)

var (
	ErrFitCheckState        = errors.New("fit check is not in a state that allows this")
	ErrFitSaveCommitUnknown = errors.New("fit check save commit outcome is unknown")
	ErrFitCheckNotFound     = errors.New("fit check not found")
	ErrFitGuideNotFound     = errors.New("fit guide not found")
	ErrFitRuleNotFound      = errors.New("fit rule not found")
	ErrInvalidFitLevel      = errors.New("invalid fit level")
	ErrInvalidFitRules      = errors.New("invalid fit rules")
	ErrFitGuideUnreadable   = errors.New("fit guide page could not be read")
	ErrFitPhotosRequired    = errors.New("at least one fit photo is required")
)

type ItemFit struct {
	Level   FitLevel
	SetAt   time.Time
	SetBy   FitSetBy
	CheckID uuid.UUID
}

type FitPhoto struct {
	ID        uuid.UUID
	ItemID    uuid.UUID
	Pose      FitPose
	ImageKey  string
	ImageURL  string
	CreatedAt time.Time
}

type FitRule struct {
	ID       uuid.UUID `json:"id"`
	Category string    `json:"category"`
	Position int       `json:"position"`
	Name     string    `json:"name"`
	Rule     string    `json:"rule"`
	GuideID  uuid.UUID `json:"guide_id"`
	BuiltIn  bool      `json:"built_in"`
}

type FitGuide struct {
	ID        uuid.UUID
	Category  string
	ItemID    uuid.UUID
	Kind      string
	URL       string
	ImageKey  string
	ImageURL  string
	Title     string
	Content   string
	CreatedAt time.Time
}

type FitFinding struct {
	Rule      string   `json:"rule"`
	Status    string   `json:"status"`
	Direction string   `json:"direction,omitempty"`
	Note      string   `json:"note"`
	Pose      FitPose  `json:"pose"`
	X         *float64 `json:"x,omitempty"`
	Y         *float64 `json:"y,omitempty"`
}

type FitCheck struct {
	ID         uuid.UUID
	ItemID     uuid.UUID
	JobID      uuid.UUID
	Dismissed  bool
	Status     string
	Level      FitLevel
	Verdict    string
	Tip        string
	Findings   []FitFinding
	Rules      []FitRule
	CreatedAt  time.Time
	FinishedAt *time.Time
}

type FitEvent struct {
	Level     FitLevel
	SetBy     FitSetBy
	CheckID   uuid.UUID
	CreatedAt time.Time
}

type SetItemFitParams struct {
	ItemID  uuid.UUID
	Level   FitLevel
	SetBy   FitSetBy
	CheckID uuid.UUID
}

type UpsertFitPhotoParams struct {
	ItemID   uuid.UUID
	Pose     FitPose
	ImageKey string
}

type CreateFitCheckParams struct {
	ID     uuid.UUID
	ItemID uuid.UUID
	JobID  uuid.UUID
	Rules  []FitRule
}

type FinishFitCheckParams struct {
	ID       uuid.UUID
	Status   string
	Level    FitLevel
	Verdict  string
	Tip      string
	Findings []FitFinding
}

type MarkFitCheckParams struct {
	ID   uuid.UUID
	From []string
	To   string
}

type FitStore interface {
	SetItemFit(ctx context.Context, in SetItemFitParams) error
	ListFitEvents(ctx context.Context, itemID uuid.UUID) ([]FitEvent, error)
	UpsertFitPhoto(ctx context.Context, in UpsertFitPhotoParams) (FitPhoto, string, error)
	DeleteFitPhoto(ctx context.Context, itemID uuid.UUID, pose FitPose) (string, error)
	ListFitPhotos(ctx context.Context, itemID uuid.UUID) ([]FitPhoto, error)
	ListFitRules(ctx context.Context, category string) ([]FitRule, error)
	AddFitRule(ctx context.Context, in FitRuleMutation, rule FitRule) error
	UpdateFitRule(ctx context.Context, in FitRuleMutation, rule FitRule) error
	DeleteFitRule(ctx context.Context, in FitRuleMutation) error
	MoveFitRule(ctx context.Context, in FitRuleMutation, delta int) error
	CreateFitGuide(ctx context.Context, g FitGuide) (FitGuide, error)
	ListFitGuides(ctx context.Context, category string, itemID uuid.UUID) ([]FitGuide, error)
	GetFitGuide(ctx context.Context, id uuid.UUID) (FitGuide, error)
	DeleteFitGuide(ctx context.Context, id uuid.UUID) (FitGuide, error)
	GetFitCheck(ctx context.Context, id uuid.UUID) (FitCheck, error)
	LatestSavedFitCheck(ctx context.Context, itemID uuid.UUID) (FitCheck, error)
	FinishFitCheck(ctx context.Context, in FinishFitCheckParams) error
	MarkFitCheck(ctx context.Context, in MarkFitCheckParams) error
	SaveFitCheck(ctx context.Context, in SetItemFitParams) error
}

type FitItemGetter interface {
	GetItem(ctx context.Context, id uuid.UUID) (Item, error)
}

type FitPageScraper interface {
	ScrapePage(ctx context.Context, rawURL string) (ProductPage, error)
}

type FitServiceInput struct {
	Logger     *slog.Logger
	Store      FitStore
	Items      FitItemGetter
	Images     ImageStorage
	Scraper    FitPageScraper
	Analyzer   FitAnalyzer
	Jobs       FitJobs
	Dispatcher FitJobDispatcher
}

type FitService struct {
	logger     *slog.Logger
	store      FitStore
	items      FitItemGetter
	images     ImageStorage
	scraper    FitPageScraper
	analyzer   FitAnalyzer
	jobs       FitJobs
	dispatcher FitJobDispatcher
}

func NewFitService(in FitServiceInput) *FitService {
	logger := in.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &FitService{
		logger: logger, store: in.Store, items: in.Items, images: in.Images, scraper: in.Scraper,
		analyzer: in.Analyzer, jobs: in.Jobs, dispatcher: in.Dispatcher,
	}
}

type ItemFitView struct {
	Item      Item
	Photos    []FitPhoto
	LastCheck *FitCheck
	Events    []FitEvent
	RuleCount int
}

func (s *FitService) SetLevel(ctx context.Context, itemID uuid.UUID, level FitLevel) (Item, error) {
	if level != FitNone && !level.Valid() {
		return Item{}, ErrInvalidFitLevel
	}
	if err := s.store.SetItemFit(ctx, SetItemFitParams{ItemID: itemID, Level: level, SetBy: FitSetByYou}); err != nil {
		return Item{}, fmt.Errorf("failed to set fit level: %w", err)
	}
	return s.items.GetItem(ctx, itemID)
}

func (s *FitService) ItemFitView(ctx context.Context, itemID uuid.UUID) (ItemFitView, error) {
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		return ItemFitView{}, err
	}
	view := ItemFitView{Item: item}
	if view.Photos, err = s.store.ListFitPhotos(ctx, itemID); err != nil {
		return ItemFitView{}, fmt.Errorf("failed to list fit photos: %w", err)
	}
	if view.Events, err = s.store.ListFitEvents(ctx, itemID); err != nil {
		return ItemFitView{}, fmt.Errorf("failed to list fit events: %w", err)
	}
	check, err := s.store.LatestSavedFitCheck(ctx, itemID)
	switch {
	case err == nil:
		view.LastCheck = &check
	case !errors.Is(err, ErrFitCheckNotFound):
		return ItemFitView{}, fmt.Errorf("failed to get last fit check: %w", err)
	}
	rules, err := s.ListRules(ctx, item.Category)
	if err != nil {
		return ItemFitView{}, err
	}
	view.RuleCount = len(rules)
	return view, nil
}

func (s *FitService) LatestFitCheck(ctx context.Context, itemID uuid.UUID) (FitCheck, error) {
	check, err := s.store.LatestSavedFitCheck(ctx, itemID)
	if err != nil {
		if errors.Is(err, ErrFitCheckNotFound) {
			return FitCheck{}, err
		}
		return FitCheck{}, fmt.Errorf("failed to get last fit check: %w", err)
	}
	return check, nil
}

type UploadFitPhotoInput struct {
	UserID    uuid.UUID
	ItemID    uuid.UUID
	Pose      FitPose
	ImageData []byte
}

func (s *FitService) UploadFitPhoto(ctx context.Context, in UploadFitPhotoInput) (FitPhoto, error) {
	processed, err := imageprocessing.ProcessImage(in.ImageData)
	if err != nil {
		return FitPhoto{}, fmt.Errorf("failed to process fit photo: %w", err)
	}
	media := imageprocessing.DetectMedia(processed)
	key := FitPhotoKey(in.UserID, in.ItemID, media.Extension)
	if err := s.images.UploadImage(ctx, in.UserID, processed, key, media.ContentType); err != nil {
		return FitPhoto{}, fmt.Errorf("failed to upload fit photo: %w", err)
	}
	photo, oldKey, err := s.store.UpsertFitPhoto(ctx, UpsertFitPhotoParams{ItemID: in.ItemID, Pose: in.Pose, ImageKey: key})
	if err != nil {
		s.deleteObject(ctx, key)
		return FitPhoto{}, fmt.Errorf("failed to save fit photo: %w", err)
	}
	if oldKey != "" {
		s.deleteObject(ctx, oldKey)
	}
	return photo, nil
}

func (s *FitService) DeleteFitPhoto(ctx context.Context, itemID uuid.UUID, pose FitPose) error {
	key, err := s.store.DeleteFitPhoto(ctx, itemID, pose)
	if err != nil {
		return fmt.Errorf("failed to delete fit photo: %w", err)
	}
	s.deleteObject(ctx, key)
	return nil
}

func (s *FitService) ListPhotos(ctx context.Context, itemID uuid.UUID) ([]FitPhoto, error) {
	photos, err := s.store.ListFitPhotos(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit photos: %w", err)
	}
	return photos, nil
}

func (s *FitService) deleteObject(ctx context.Context, key string) {
	if err := s.images.DeleteImage(ctx, key); err != nil {
		s.logger.WarnContext(ctx, "failed to delete fit object", slog.String("key", key), slog.Any("error", err))
	}
}

const (
	maxFitRules       = 20
	maxFitRuleName    = 32
	maxFitRuleText    = 160
	maxFitGuideText   = 8000
	maxFitGuideTitle  = 200
	fitGuideKindLink  = "link"
	fitGuideKindPhoto = "photo"
)

func (s *FitService) ListRules(ctx context.Context, category string) ([]FitRule, error) {
	rules, err := s.store.ListFitRules(ctx, category)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit rules: %w", err)
	}
	if len(rules) == 0 {
		return defaultFitRules(category), nil
	}
	return rules, nil
}

type FitRuleMutation struct {
	Category string
	ID       uuid.UUID
	Defaults []FitRule
	Max      int
}

func (s *FitService) ruleMutation(category string, id uuid.UUID) FitRuleMutation {
	return FitRuleMutation{Category: category, ID: id, Defaults: defaultFitRules(category), Max: maxFitRules}
}

func cleanFitRule(r FitRule) (FitRule, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.Rule = strings.TrimSpace(r.Rule)
	if n := utf8.RuneCountInString(r.Name); n == 0 || n > maxFitRuleName {
		return FitRule{}, ErrInvalidFitRules
	}
	if n := utf8.RuneCountInString(r.Rule); n == 0 || n > maxFitRuleText {
		return FitRule{}, ErrInvalidFitRules
	}
	return r, nil
}

func (s *FitService) AddRule(ctx context.Context, category string, r FitRule) ([]FitRule, error) {
	rule, err := cleanFitRule(r)
	if err != nil {
		return nil, err
	}
	if err := s.store.AddFitRule(ctx, s.ruleMutation(category, uuid.Nil), rule); err != nil {
		return nil, fmt.Errorf("failed to add fit rule: %w", err)
	}
	return s.ListRules(ctx, category)
}

type UpdateRuleInput struct {
	Category string
	ID       uuid.UUID
	Name     string
	Rule     string
}

func (s *FitService) UpdateRule(ctx context.Context, in UpdateRuleInput) ([]FitRule, error) {
	rule, err := cleanFitRule(FitRule{Name: in.Name, Rule: in.Rule})
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateFitRule(ctx, s.ruleMutation(in.Category, in.ID), rule); err != nil {
		return nil, fmt.Errorf("failed to update fit rule: %w", err)
	}
	return s.ListRules(ctx, in.Category)
}

func (s *FitService) DeleteRule(ctx context.Context, category string, id uuid.UUID) ([]FitRule, error) {
	if err := s.store.DeleteFitRule(ctx, s.ruleMutation(category, id)); err != nil {
		return nil, fmt.Errorf("failed to delete fit rule: %w", err)
	}
	return s.ListRules(ctx, category)
}

type MoveRuleInput struct {
	Category string
	ID       uuid.UUID
	Delta    int
}

func (s *FitService) MoveRule(ctx context.Context, in MoveRuleInput) ([]FitRule, error) {
	if err := s.store.MoveFitRule(ctx, s.ruleMutation(in.Category, in.ID), in.Delta); err != nil {
		return nil, fmt.Errorf("failed to move fit rule: %w", err)
	}
	return s.ListRules(ctx, in.Category)
}

type AddLinkGuideInput struct {
	Category string
	ItemID   uuid.UUID
	URL      string
}

func (s *FitService) AddLinkGuide(ctx context.Context, in AddLinkGuideInput) (FitGuide, error) {
	page, err := s.scraper.ScrapePage(ctx, in.URL)
	if err != nil {
		return FitGuide{}, fmt.Errorf("%w: %w", ErrFitGuideUnreadable, err)
	}
	text := strings.TrimSpace(page.Text)
	if text == "" {
		return FitGuide{}, ErrFitGuideUnreadable
	}
	title := truncateRunes(strings.TrimSpace(page.Details.Title), maxFitGuideTitle)
	if title == "" {
		if u, err := url.Parse(in.URL); err == nil {
			title = u.Hostname()
		}
	}
	guide, err := s.store.CreateFitGuide(ctx, FitGuide{
		Category: in.Category,
		ItemID:   in.ItemID,
		Kind:     fitGuideKindLink,
		URL:      in.URL,
		Title:    title,
		Content:  truncateRunes(text, maxFitGuideText),
	})
	if err != nil {
		return FitGuide{}, fmt.Errorf("failed to save fit guide: %w", err)
	}
	return guide, nil
}

type AddPhotoGuideInput struct {
	UserID    uuid.UUID
	Category  string
	ItemID    uuid.UUID
	Title     string
	ImageData []byte
}

func (s *FitService) AddPhotoGuide(ctx context.Context, in AddPhotoGuideInput) (FitGuide, error) {
	title := truncateRunes(strings.TrimSpace(in.Title), maxFitGuideTitle)
	if title == "" {
		title = "Reference photo"
	}
	processed, err := imageprocessing.ProcessImage(in.ImageData)
	if err != nil {
		return FitGuide{}, fmt.Errorf("failed to process guide photo: %w", err)
	}
	media := imageprocessing.DetectMedia(processed)
	key := FitGuideKey(in.UserID, media.Extension)
	if err := s.images.UploadImage(ctx, in.UserID, processed, key, media.ContentType); err != nil {
		return FitGuide{}, fmt.Errorf("failed to upload guide photo: %w", err)
	}
	guide, err := s.store.CreateFitGuide(ctx, FitGuide{Category: in.Category, ItemID: in.ItemID, Kind: fitGuideKindPhoto, ImageKey: key, Title: title})
	if err != nil {
		s.deleteObject(ctx, key)
		return FitGuide{}, fmt.Errorf("failed to save fit guide: %w", err)
	}
	return guide, nil
}

func (s *FitService) DeleteGuide(ctx context.Context, id uuid.UUID) error {
	guide, err := s.store.DeleteFitGuide(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete fit guide: %w", err)
	}
	if guide.ImageKey != "" {
		s.deleteObject(ctx, guide.ImageKey)
	}
	return nil
}

func (s *FitService) ListGuides(ctx context.Context, category string, itemID uuid.UUID) ([]FitGuide, error) {
	guides, err := s.store.ListFitGuides(ctx, category, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list fit guides: %w", err)
	}
	return guides, nil
}
