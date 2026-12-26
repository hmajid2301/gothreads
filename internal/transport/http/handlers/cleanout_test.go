package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCleanoutHandlerShow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		setup      func(svc *mocks.MockCleanoutService)
		contains   []string
		notContain []string
	}{
		{
			name: "no open session shows the scope chips",
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Open(mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(service.CleanoutFollowUp{}, service.ErrNotFound)
			},
			contains: []string{
				`<title>Clean-out`,
				`hx-post="/wardrobe/clean-out"`,
				`hx-vals="{&#34;scope&#34;:&#34;all&#34;}"`,
				`hx-vals="{&#34;category&#34;:&#34;Shoes&#34;,&#34;scope&#34;:&#34;category&#34;}"`,
				`hx-vals="{&#34;scope&#34;:&#34;not_worn&#34;}"`,
				`data-scope="Not worn in 6 months" disabled`,
			},
			notContain: []string{"data-cleanout-card", "data-cleanout-followup"},
		},
		{
			name: "the last clean-out's sell and repair lists sit above the scope chips",
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Open(mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(cleanoutFollowUp(), nil)
			},
			contains: []string{
				"data-cleanout-followup",
				"2 still to do",
				fmt.Sprintf(`hx-post="/items/%s/archive"`, cleanoutBlazer.ID),
				`hx-ext="ignore:json-enc"`,
				`name="destination" value="sold"`,
				`name="why" value="not_my_style"`,
				"Mark sold",
				"Sold for £45<",
				fmt.Sprintf(`hx-get="/repairs/new?item=%s"`, cleanoutBoots.ID),
				"Log a repair",
				"Repair logged",
				`id="repair-modal"`,
				`hx-post="/wardrobe/clean-out"`,
			},
		},
		{
			name: "open session resumes on the current card",
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Open(mock.Anything).Return(cleanoutDeck(), nil)
			},
			contains: []string{
				fmt.Sprintf(`data-cleanout-card=%q`, cleanoutBlazer.ID),
				"Navy Blazer",
				"3 of 4",
				"Keep 1 · Sell 1 · Donate 0 · Repair 0",
				"Never worn",
				"£180.00",
				"Fits badly",
				`aria-keyshortcuts="k"`,
				`aria-keyshortcuts="ArrowRight"`,
				`hx-post="/wardrobe/clean-out/decisions"`,
				`&#34;decision&#34;:&#34;donate&#34;`,
				`hx-post="/wardrobe/clean-out/undo"`,
				`id="cleanout-keep"`,
				`id="cleanout-sell"`,
				`id="cleanout-donate"`,
				`id="cleanout-repair"`,
				`id="cleanout-skip"`,
				`id="cleanout-undo"`,
				`id="cleanout-status" role="status"`,
				`hx-sync="#cleanout:replace"`,
			},
			notContain: []string{"hx-vals=\"{&#34;scope&#34;"},
		},
		{
			name: "finished deck shows the summary with lists you can change and apply",
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Open(mock.Anything).Return(cleanoutSummaryDeck(), nil)
			},
			contains: []string{
				"data-cleanout-done",
				"Keep 1 · Sell 0 · Donate 1 · Repair 0",
				"1 skipped",
				`data-cleanout-group="donate"`,
				`data-cleanout-group="keep"`,
				`data-cleanout-group="skip"`,
				fmt.Sprintf(`data-cleanout-row=%q`, cleanoutBlazer.ID),
				`data-decision="donate" aria-pressed="true"`,
				`data-decision="keep" aria-pressed="false"`,
				`hx-post="/wardrobe/clean-out/apply"`,
				`name="why" value="not_my_style" checked`,
				`id="cleanout-apply"`,
			},
			notContain: []string{"data-cleanout-card", `data-cleanout-group="sell"`},
		},
		{
			name: "summary without donations skips the why",
			setup: func(svc *mocks.MockCleanoutService) {
				deck := cleanoutSummaryDeck()
				deck.Tally = map[string]int{service.CleanoutKeep: 1}
				deck.Groups = map[string][]service.Item{service.CleanoutKeep: {cleanoutBoots}}
				svc.EXPECT().Open(mock.Anything).Return(deck, nil)
			},
			contains:   []string{`id="cleanout-apply"`},
			notContain: []string{`name="why"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockCleanoutService(t)
			tt.setup(svc)
			rec := serveCleanout(t, svc, httptest.NewRequest(http.MethodGet, "/wardrobe/clean-out", nil))

			require.Equal(t, http.StatusOK, rec.Code)
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, rec.Body.String(), unwanted)
			}
		})
	}
}

func TestUnitCleanoutHandlerActions(t *testing.T) {
	t.Parallel()

	sessionID := cleanoutDeck().Session.ID
	itemID := cleanoutBlazer.ID

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		setup      func(svc *mocks.MockCleanoutService)
		wantStatus int
		contains   []string
		notContain []string
	}{
		{
			name:   "start a category clean-out",
			method: http.MethodPost, target: "/wardrobe/clean-out",
			body: `{"scope":"category","category":"Shoes"}`,
			setup: func(svc *mocks.MockCleanoutService) {
				deck := cleanoutDeck()
				deck.Session.Scope = service.CleanoutScope{Category: "Shoes"}
				svc.EXPECT().Start(mock.Anything, deck.Session.Scope).Return(deck, nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{`id="cleanout"`, "data-cleanout-card"},
			notContain: []string{"Carrying on your open clean-out"},
		},
		{
			name:   "start resumes the open clean-out in another scope",
			method: http.MethodPost, target: "/wardrobe/clean-out",
			body: `{"scope":"all"}`,
			setup: func(svc *mocks.MockCleanoutService) {
				deck := cleanoutDeck()
				deck.Session.Scope = service.CleanoutScope{Category: "Shoes"}
				svc.EXPECT().Start(mock.Anything, service.CleanoutScope{}).Return(deck, nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"data-cleanout-card", "Carrying on your open clean-out"},
		},
		{
			name:   "start a not-worn clean-out",
			method: http.MethodPost, target: "/wardrobe/clean-out",
			body: `{"scope":"not_worn"}`,
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Start(mock.Anything, service.CleanoutScope{NotWornMonths: service.CleanoutNotWornMonths}).Return(cleanoutDeck(), nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"data-cleanout-card"},
		},
		{
			name:   "category scope needs a category",
			method: http.MethodPost, target: "/wardrobe/clean-out",
			body:       `{"scope":"category"}`,
			wantStatus: http.StatusBadRequest,
			contains:   []string{`role="alert"`, "Invalid value for category."},
		},
		{
			name:   "decide deals the next card",
			method: http.MethodPost, target: "/wardrobe/clean-out/decisions",
			body: fmt.Sprintf(`{"session_id":%q,"item_id":%q,"decision":"repair"}`, sessionID, itemID),
			setup: func(svc *mocks.MockCleanoutService) {
				in := service.CleanoutDecisionInput{SessionID: sessionID, ItemID: itemID, Decision: service.CleanoutRepair}
				svc.EXPECT().Decide(mock.Anything, in).Return(cleanoutDeck(), nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{`id="cleanout"`, "Navy Blazer", `<p id="cleanout-status" hx-swap-oob="innerHTML">3 of 4: Navy Blazer</p>`},
		},
		{
			name:   "decide rejects an unknown decision",
			method: http.MethodPost, target: "/wardrobe/clean-out/decisions",
			body:       fmt.Sprintf(`{"session_id":%q,"item_id":%q,"decision":"bin"}`, sessionID, itemID),
			wantStatus: http.StatusBadRequest,
			contains:   []string{"Invalid value for decision."},
		},
		{
			name:   "decide on an ended session",
			method: http.MethodPost, target: "/wardrobe/clean-out/decisions",
			body: fmt.Sprintf(`{"session_id":%q,"item_id":%q,"decision":"keep"}`, sessionID, itemID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Decide(mock.Anything, mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
				svc.EXPECT().Open(mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
			},
			wantStatus: http.StatusNotFound,
			contains:   []string{"That clean-out has ended. Reload to carry on."},
		},
		{
			name:   "decide after a newer clean-out started elsewhere",
			method: http.MethodPost, target: "/wardrobe/clean-out/decisions",
			body: fmt.Sprintf(`{"session_id":%q,"item_id":%q,"decision":"keep"}`, uuid.Must(uuid.NewV7()), itemID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Decide(mock.Anything, mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
				svc.EXPECT().Open(mock.Anything).Return(cleanoutDeck(), nil)
			},
			wantStatus: http.StatusNotFound,
			contains:   []string{"That clean-out has ended. Reload to carry on."},
			notContain: []string{"data-cleanout-card"},
		},
		{
			name:   "decide on a piece archived mid-session deals a fresh deck",
			method: http.MethodPost, target: "/wardrobe/clean-out/decisions",
			body: fmt.Sprintf(`{"session_id":%q,"item_id":%q,"decision":"keep"}`, sessionID, uuid.Must(uuid.NewV7())),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Decide(mock.Anything, mock.Anything).Return(service.CleanoutDeck{}, service.ErrNotFound)
				svc.EXPECT().Open(mock.Anything).Return(cleanoutDeck(), nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"Navy Blazer", "That piece is no longer in your wardrobe"},
			notContain: []string{"That clean-out has ended"},
		},
		{
			name:   "undo deals the undone card",
			method: http.MethodPost, target: "/wardrobe/clean-out/undo",
			body: fmt.Sprintf(`{"session_id":%q}`, sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Undo(mock.Anything, sessionID).Return(cleanoutDeck(), nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"Navy Blazer"},
		},
		{
			name:   "undo with nothing decided",
			method: http.MethodPost, target: "/wardrobe/clean-out/undo",
			body: fmt.Sprintf(`{"session_id":%q}`, sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Undo(mock.Anything, sessionID).Return(service.CleanoutDeck{}, service.ErrNotFound)
			},
			wantStatus: http.StatusNotFound,
			contains:   []string{"Nothing to undo"},
		},
		{
			name:   "end the session",
			method: http.MethodDelete, target: fmt.Sprintf("/wardrobe/clean-out/%s", sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Discard(mock.Anything, sessionID).Return(nil)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(service.CleanoutFollowUp{}, service.ErrNotFound)
			},
			wantStatus: http.StatusOK,
			contains:   []string{`hx-post="/wardrobe/clean-out"`, "Clean-out ended"},
		},
		{
			name:   "apply archives donations with one undo toast",
			method: http.MethodPost, target: "/wardrobe/clean-out/apply",
			body: fmt.Sprintf(`{"session_id":%q,"why":"doesnt_fit"}`, sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Apply(mock.Anything, service.CleanoutApplyInput{SessionID: sessionID, Why: "doesnt_fit"}).Return([]uuid.UUID{cleanoutBlazer.ID, cleanoutBoots.ID}, nil)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(cleanoutFollowUp(), nil)
			},
			wantStatus: http.StatusOK,
			contains: []string{
				`id="cleanout"`,
				"data-cleanout-followup",
				"Clean-out applied: 2 pieces donated",
				`hx-post="/items/bulk"`,
				"&#34;action&#34;:&#34;unarchive&#34;",
				cleanoutBlazer.ID.String(),
				`<p id="cleanout-status" hx-swap-oob="innerHTML">Clean-out applied</p>`,
			},
		},
		{
			name:   "apply without donations",
			method: http.MethodPost, target: "/wardrobe/clean-out/apply",
			body: fmt.Sprintf(`{"session_id":%q}`, sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Apply(mock.Anything, service.CleanoutApplyInput{SessionID: sessionID}).Return(nil, nil)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(service.CleanoutFollowUp{}, service.ErrNotFound)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"Clean-out applied"},
			notContain: []string{`hx-post="/items/bulk"`, "data-cleanout-followup"},
		},
		{
			name:   "apply twice shows the applied state",
			method: http.MethodPost, target: "/wardrobe/clean-out/apply",
			body: fmt.Sprintf(`{"session_id":%q}`, sessionID),
			setup: func(svc *mocks.MockCleanoutService) {
				svc.EXPECT().Apply(mock.Anything, mock.Anything).Return(nil, service.ErrNotFound)
				svc.EXPECT().Scopes(mock.Anything).Return(cleanoutScopes, nil)
				svc.EXPECT().FollowUp(mock.Anything).Return(cleanoutFollowUp(), nil)
			},
			wantStatus: http.StatusOK,
			contains:   []string{"data-cleanout-followup", "That clean-out was already applied or ended"},
			notContain: []string{`hx-post="/items/bulk"`},
		},
		{
			name:   "apply rejects an unknown why",
			method: http.MethodPost, target: "/wardrobe/clean-out/apply",
			body:       fmt.Sprintf(`{"session_id":%q,"why":"bored"}`, sessionID),
			wantStatus: http.StatusBadRequest,
			contains:   []string{"Invalid value for why."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockCleanoutService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			req := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("HX-Request", "true")

			rec := serveCleanout(t, svc, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			for _, want := range tt.contains {
				assert.Contains(t, rec.Body.String(), want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, rec.Body.String(), unwanted)
			}
		})
	}
}

var (
	cleanoutNow    = time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	cleanoutBlazer = service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Navy Blazer", Category: "Outerwear", Brand: "Suitsupply",
		Fit: service.ItemFit{Level: service.FitBadly},
	}
	cleanoutBoots = service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chelsea Boots", Category: "Shoes", Brand: "R.M. Williams"}
	cleanoutScopes = []service.CleanoutScopeOption{
		{Scope: service.CleanoutScope{}, Label: "All", Count: 4},
		{Scope: service.CleanoutScope{NotWornMonths: 6}, Label: "Not worn in 6 months", Count: 0},
		{Scope: service.CleanoutScope{Category: "Shoes"}, Label: "Shoes", Count: 2},
	}
)

func cleanoutDeck() service.CleanoutDeck {
	return service.CleanoutDeck{
		Session: service.CleanoutSession{ID: uuid.FromStringOrNil("0194a7c2-0000-7000-8000-000000000001")},
		Cards: []service.CleanoutCard{
			{Item: cleanoutBlazer, CostPerWear: &service.Money{Minor: 18000, Currency: "GBP"}},
			{Item: service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", WearCount: 40}, LastWorn: cleanoutNow.AddDate(0, 0, -2)},
		},
		Total: 4,
		Tally: map[string]int{service.CleanoutKeep: 1, service.CleanoutSell: 1},
	}
}

func cleanoutSummaryDeck() service.CleanoutDeck {
	deck := cleanoutDeck()
	deck.Cards = nil
	deck.Total = 3
	deck.Tally = map[string]int{service.CleanoutKeep: 1, service.CleanoutDonate: 1, service.CleanoutSkip: 1}
	deck.Groups = map[string][]service.Item{
		service.CleanoutDonate: {cleanoutBlazer},
		service.CleanoutKeep:   {cleanoutBoots},
		service.CleanoutSkip:   {{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", Category: "Tops"}},
	}
	return deck
}

func cleanoutFollowUp() service.CleanoutFollowUp {
	sold := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Suede Loafers", Category: "Shoes", Archived: true,
		Archive: service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 4500, Currency: "GBP"}},
	}
	resoled := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Derby Shoes", Category: "Shoes"}
	return service.CleanoutFollowUp{
		AppliedAt: cleanoutNow,
		Sell:      []service.CleanoutFollowUpItem{{Item: cleanoutBlazer}, {Item: sold}},
		Repair:    []service.CleanoutFollowUpItem{{Item: cleanoutBoots}, {Item: resoled, RepairLogged: true}},
	}
}

func serveCleanout(t *testing.T, svc *mocks.MockCleanoutService, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()

	h := handlers.NewCleanoutHandler(handlers.NewCleanoutHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  svc,
		Validate: httptransport.NewRequestValidator(),
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /wardrobe/clean-out", h.Show)
	mux.HandleFunc("POST /wardrobe/clean-out", h.Start)
	mux.HandleFunc("POST /wardrobe/clean-out/decisions", h.Decide)
	mux.HandleFunc("POST /wardrobe/clean-out/undo", h.Undo)
	mux.HandleFunc("DELETE /wardrobe/clean-out/{id}", h.Discard)
	mux.HandleFunc("POST /wardrobe/clean-out/apply", h.Apply)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req.WithContext(clock.WithNow(req.Context(), cleanoutNow)))
	return rec
}
