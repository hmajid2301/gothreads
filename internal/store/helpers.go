package store

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func toPtr[T any](v T) *T { return &v }

func firstNonEmptyPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func ptrToString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrToInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func intFromInt32Ptr(n *int32) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}

func timeFromTimestamptz(ts pgtype.Timestamptz) time.Time {
	if !ts.Valid {
		return time.Time{}
	}
	return ts.Time
}

func mapNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || isRLSViolation(err) {
		return service.ErrNotFound
	}
	return err
}

func isRLSViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

func toMoney(minor *int64, currency *string) *service.Money {
	if minor == nil || currency == nil {
		return nil
	}
	return &service.Money{Minor: *minor, Currency: *currency}
}

func toOutfit(o db.Outfit) service.Outfit {
	return service.Outfit{
		ID:          o.ID,
		Name:        o.Name,
		Description: ptrToString(o.Description),
		Favourite:   o.Favourite,
		IsDraft:     o.IsDraft,
		Seasons:     nonNilSeasons(o.Seasons),
		CreatedAt:   timeFromTimestamptz(o.CreatedAt),
	}
}

func nonNilSeasons(seasons []string) []string {
	return service.NormalizeSeasons(seasons)
}

func toUser(user db.User) service.User {
	return service.User{
		ID:           user.ID,
		Email:        user.Email,
		Name:         user.Name,
		OAuthSubject: ptrToString(user.OauthSubject),
	}
}

func snapshotFromJob(job db.Job) service.JobSnapshot {
	return service.JobSnapshot{
		ID:           job.ID,
		UserID:       job.UserID,
		Kind:         job.Kind,
		Label:        job.Label,
		Status:       string(job.Status),
		RiverJobID:   ptrToInt64(job.RiverJobID),
		HasRiverJob:  job.RiverJobID != nil,
		Payload:      job.Payload,
		Result:       job.Result,
		ErrorMessage: ptrToString(job.ErrorMessage),
		ResourceID:   job.ResourceID.UUID,
		HasResource:  job.ResourceID.Valid,
		CreatedAt:    timeFromTimestamptz(job.CreatedAt),
		UpdatedAt:    timeFromTimestamptz(job.UpdatedAt),
	}
}

func snapshotFromRecentJobRow(row db.ListRecentJobsByKindRow) service.JobSnapshot {
	return service.JobSnapshot{
		ID:           row.ID,
		UserID:       row.UserID,
		Kind:         row.Kind,
		Label:        row.Label,
		Status:       string(row.Status),
		RiverJobID:   ptrToInt64(row.RiverJobID),
		HasRiverJob:  row.RiverJobID != nil,
		Payload:      row.Payload,
		Result:       row.Result,
		ErrorMessage: ptrToString(row.ErrorMessage),
		ResourceID:   row.ResourceID.UUID,
		HasResource:  row.ResourceID.Valid,
		CreatedAt:    timeFromTimestamptz(row.CreatedAt),
		UpdatedAt:    timeFromTimestamptz(row.UpdatedAt),
		ItemName:     ptrToString(row.ItemName),
		ItemCategory: ptrToString(row.ItemCategory),
		ItemBrand:    ptrToString(row.ItemBrand),
		ItemImageURL: ptrToString(row.ItemImageUrl),
	}
}

func unmarshalMaterials(data []byte) []service.Material {
	var materials []service.Material
	if err := json.Unmarshal(data, &materials); err != nil || len(materials) == 0 {
		return nil
	}
	return materials
}
