package flash

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

type Kind string

const (
	ItemArchived           Kind = "item_archived"
	ItemRestored           Kind = "item_restored"
	ItemUnarchived         Kind = "item_unarchived"
	ItemArchiveSaved       Kind = "item_archive_saved"
	FormalitySaved         Kind = "formality_saved"
	RepairCollected        Kind = "repair_collected"
	RepairLogged           Kind = "repair_logged"
	RepairUpdated          Kind = "repair_updated"
	RepairDeleted          Kind = "repair_deleted"
	CollectionCreated      Kind = "collection_created"
	CollectionDeleted      Kind = "collection_deleted"
	ImportDone             Kind = "import_done"
	StylistChatDeleted     Kind = "stylist_chat_deleted"
	PhotosShared           Kind = "photos_shared"
	PhotosSharedNoLink     Kind = "photos_shared_no_link"
	OutfitReused           Kind = "outfit_reused"
	OutfitReusedPlanned    Kind = "outfit_reused_planned"
	OutfitReusedPlanFailed Kind = "outfit_reused_plan_failed"
	OutfitSaved            Kind = "outfit_saved"
	OutfitUnsaved          Kind = "outfit_unsaved"
	OutfitWornDaysUpdated  Kind = "outfit_worn_days_updated"
	OutfitEditUndone       Kind = "outfit_edit_undone"
)

const maxN = 400

const (
	CookieName = "gothreads_flash"
	Header     = "X-Gothreads-Flash"
	maxAge     = 60
)

var ErrInvalid = errors.New("invalid flash")

var idCounts = map[Kind]int{
	ItemArchived:           1,
	ItemRestored:           1,
	ItemUnarchived:         1,
	ItemArchiveSaved:       1,
	FormalitySaved:         0,
	RepairCollected:        1,
	RepairLogged:           0,
	RepairUpdated:          0,
	RepairDeleted:          0,
	CollectionCreated:      1,
	CollectionDeleted:      0,
	ImportDone:             1,
	StylistChatDeleted:     0,
	PhotosShared:           0,
	PhotosSharedNoLink:     0,
	OutfitReused:           0,
	OutfitReusedPlanned:    1,
	OutfitReusedPlanFailed: 0,
	OutfitSaved:            0,
	OutfitUnsaved:          0,
	OutfitEditUndone:       0,
}

// The outfit ID followed by its previous pieces, so the toast can undo the edit.
var idRanges = map[Kind][2]int{
	OutfitWornDaysUpdated: {2, 51},
}

type Message struct {
	Kind Kind        `json:"kind"`
	IDs  []uuid.UUID `json:"ids"`
	N    int         `json:"n,omitempty"`
	On   string      `json:"on,omitempty"`
}

func (m Message) validate() error {
	if err := m.validateIDCount(); err != nil {
		return err
	}
	if m.On != "" {
		if _, err := time.Parse(time.DateOnly, m.On); err != nil {
			return fmt.Errorf("%w: on %q is not a date", ErrInvalid, m.On)
		}
	}
	if m.N < 0 || m.N > maxN {
		return fmt.Errorf("%w: n %d out of range", ErrInvalid, m.N)
	}
	for _, id := range m.IDs {
		if id == uuid.Nil {
			return fmt.Errorf("%w: nil id", ErrInvalid)
		}
	}
	return nil
}

func (m Message) validateIDCount() error {
	if r, ok := idRanges[m.Kind]; ok {
		if len(m.IDs) < r[0] || len(m.IDs) > r[1] {
			return fmt.Errorf("%w: kind %q wants %d-%d ids, got %d", ErrInvalid, m.Kind, r[0], r[1], len(m.IDs))
		}
		return nil
	}
	want, ok := idCounts[m.Kind]
	if !ok {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalid, m.Kind)
	}
	if len(m.IDs) != want {
		return fmt.Errorf("%w: kind %q wants %d ids, got %d", ErrInvalid, m.Kind, want, len(m.IDs))
	}
	return nil
}

func Encode(m Message) (string, error) {
	if err := m.validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("failed to encode flash: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func Decode(value string) (Message, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return Message{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	var m Message
	if err := json.Unmarshal(raw, &m); err != nil {
		return Message{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := m.validate(); err != nil {
		return Message{}, err
	}
	return m, nil
}

func Set(w http.ResponseWriter, r *http.Request, m Message) error {
	value, err := Encode(m)
	if err != nil {
		return err
	}
	http.SetCookie(w, cookie(r, value, maxAge))
	return nil
}

func Middleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(CookieName)
			if err != nil || !rendersFullPage(r) {
				next.ServeHTTP(w, r)
				return
			}
			http.SetCookie(w, cookie(r, "", -1))
			m, err := Decode(c.Value)
			if err != nil {
				logger.DebugContext(r.Context(), "ignored flash cookie", slog.Any("error", err))
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set(Header, "1")
			next.ServeHTTP(w, r.WithContext(WithMessage(r.Context(), m)))
		})
	}
}

type ctxKey struct{}

func WithMessage(ctx context.Context, m Message) context.Context {
	return context.WithValue(ctx, ctxKey{}, m)
}

func FromContext(ctx context.Context) (Message, bool) {
	m, ok := ctx.Value(ctxKey{}).(Message)
	return m, ok
}

func rendersFullPage(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if r.Header.Get("HX-Boosted") == "true" {
		return true
	}
	return r.Header.Get("HX-Request") != "true" && !strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}

func cookie(r *http.Request, value string, age int) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   age,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
}
