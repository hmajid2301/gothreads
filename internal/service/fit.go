package service

import (
	"context"
	"errors"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrFitCheckState      = errors.New("fit check is not in a state that allows this")
	ErrFitCheckNotFound   = errors.New("fit check not found")
	ErrFitGuideNotFound   = errors.New("fit guide not found")
	ErrInvalidFitLevel    = errors.New("invalid fit level")
	ErrInvalidFitRules    = errors.New("invalid fit rules")
	ErrFitGuideUnreadable = errors.New("fit guide page could not be read")
	ErrFitPhotosRequired  = errors.New("at least one fit photo is required")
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
	ReplaceFitRules(ctx context.Context, category string, rules []FitRule) ([]FitRule, error)
	CreateFitGuide(ctx context.Context, g FitGuide) (FitGuide, error)
	ListFitGuides(ctx context.Context, category string, itemID uuid.UUID) ([]FitGuide, error)
	GetFitGuide(ctx context.Context, id uuid.UUID) (FitGuide, error)
	DeleteFitGuide(ctx context.Context, id uuid.UUID) (FitGuide, error)
	CreateFitCheck(ctx context.Context, in CreateFitCheckParams) (FitCheck, error)
	GetFitCheck(ctx context.Context, id uuid.UUID) (FitCheck, error)
	LatestSavedFitCheck(ctx context.Context, itemID uuid.UUID) (FitCheck, error)
	FinishFitCheck(ctx context.Context, in FinishFitCheckParams) error
	MarkFitCheck(ctx context.Context, in MarkFitCheckParams) error
}
