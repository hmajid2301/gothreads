package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	transportmcp "gothreads/internal/transport/mcp"
	"gothreads/internal/transport/mcp/mocks"
)

const (
	resourceURL = "https://wardrobe.example.com/mcp"
	readScope   = "gothreads:read"
	writeScope  = "gothreads:write"
)

func TestUnitMCPAuth(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	future := time.Now().Add(time.Hour).Unix()

	tests := []struct {
		name          string
		token         func(env *testEnv) string
		knownUser     bool
		wantStatus    int
		wantChallenge string
	}{
		{
			name:          "missing token",
			token:         func(*testEnv) string { return "" },
			wantStatus:    http.StatusUnauthorized,
			wantChallenge: `resource_metadata="https://wardrobe.example.com/.well-known/oauth-protected-resource/mcp"`,
		},
		{
			name:          "garbage token",
			token:         func(*testEnv) string { return "not-a-jwt" },
			wantStatus:    http.StatusUnauthorized,
			wantChallenge: `error="invalid_token"`,
		},
		{
			name: "token from another issuer",
			token: func(env *testEnv) string {
				other := gothreadstest.NewTestOIDCProvider(env.t, resourceURL)
				return other.IssueToken(env.t, map[string]any{"sub": "user-sub", "scope": readScope})
			},
			knownUser:     true,
			wantStatus:    http.StatusUnauthorized,
			wantChallenge: `error="invalid_token"`,
		},
		{
			name: "web login client audience rejected",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "aud": "gothreads-web", "scope": readScope})
			},
			knownUser:     true,
			wantStatus:    http.StatusUnauthorized,
			wantChallenge: `error="invalid_token"`,
		},
		{
			name: "expired token",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "scope": readScope, "exp": time.Now().Add(-time.Minute).Unix()})
			},
			knownUser:  true,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "missing read scope",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "scope": "openid profile", "exp": future})
			},
			knownUser:     true,
			wantStatus:    http.StatusForbidden,
			wantChallenge: `error="insufficient_scope"`,
		},
		{
			name: "unknown user is not auto-provisioned",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "scope": readScope})
			},
			wantStatus:    http.StatusUnauthorized,
			wantChallenge: `error="invalid_token"`,
		},
		{
			name: "valid token",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "scope": readScope})
			},
			knownUser:  true,
			wantStatus: http.StatusOK,
		},
		{
			name: "valid token with scp array",
			token: func(env *testEnv) string {
				return env.provider.IssueToken(env.t, map[string]any{"sub": "user-sub", "scp": []string{readScope}})
			},
			knownUser:  true,
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			if tt.knownUser {
				env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID, Name: "Ada"}, nil).Maybe()
			} else {
				env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{}, service.ErrNotFound).Maybe()
			}

			resp := env.post(t, tt.token(env), `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			if tt.wantChallenge != "" {
				assert.Contains(t, resp.Header.Get("WWW-Authenticate"), tt.wantChallenge)
			}
		})
	}
}

func TestUnitMCPMetadata(t *testing.T) {
	t.Parallel()

	env := newTestEnv(t)
	req := httptest.NewRequest(http.MethodGet, env.handler.MetadataPath, nil)
	w := httptest.NewRecorder()
	env.handler.Metadata.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "/.well-known/oauth-protected-resource/mcp", env.handler.MetadataPath)
	assert.Equal(t, resourceURL, body["resource"])
	assert.Equal(t, []any{env.provider.Issuer()}, body["authorization_servers"])
	assert.Contains(t, body["scopes_supported"], writeScope)
}

func TestUnitMCPTools(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		scopes    string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
		wantNot   []string
	}{
		{
			name: "search items maps filter and trims output",
			tool: "search_items", args: `{"query":"linen","season":"summer","limit":1}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "linen", Season: "summer"}).
					Return([]service.Item{{ID: itemID, Name: "Linen shirt", Category: "tops"}, {ID: uuid.Must(uuid.NewV7()), Name: "Linen trousers"}}, nil)
			},
			wantJSON: []string{`"total":2`, `"name":"Linen shirt"`},
		},
		{
			name: "search items filters by swatch and returns it",
			tool: "search_items", args: `{"swatch":"light blue"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Swatch: "Light blue"}).
					Return([]service.Item{{ID: itemID, Name: "Oxford", Color: "Sky", ColorSwatch: "Light blue"}}, nil)
			},
			wantJSON: []string{`"color":"Sky"`, `"color_swatch":"Light blue"`},
		},
		{
			name: "search items rejects an unknown swatch",
			tool: "search_items", args: `{"swatch":"teal"}`,
			wantError: "swatch must be one of: Beige, Black",
		},
		{
			name: "search items rejects bad season",
			tool: "search_items", args: `{"season":"monsoon"}`,
			wantError: "season must be spring, summer, autumn or winter",
		},
		{
			name: "get item not found",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name: "internal errors are not leaked",
			tool: "list_wishlist", args: `{}`,
			setup: func(env *testEnv) {
				env.wantsR.EXPECT().ListWants(mock.Anything).Return(nil, fmt.Errorf("pq: secret dsn detail"))
			},
			wantError: "failed to run list_wishlist",
		},
		{
			name: "calendar range too long",
			tool: "get_calendar", args: `{"from":"2026-01-01","to":"2026-12-31"}`,
			wantError: "at most 92 days",
		},
		{
			name: "suggest uses forecast rain chance",
			tool: "suggest_outfits_for_day", args: `{}`,
			setup: func(env *testEnv) {
				env.weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{"2026-12-18": {PrecipChance: 80}}, nil)
				env.outfits.EXPECT().SuggestForDay(mock.Anything, today, 80, 3).
					Return([]service.OutfitSuggestion{{Outfit: service.Outfit{ID: outfitID, Name: "Rainy day"}, Reason: "rain"}}, nil)
			},
			wantJSON: []string{`"precip_chance":80`, `"name":"Rainy day"`},
		},
		{
			name: "write tool without write scope",
			tool: "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name:   "log wear today",
			scopes: writeScope,
			tool:   "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.wear.EXPECT().LogWear(mock.Anything, service.CreateWearEventInput{ItemID: itemID, WornOn: today, Source: service.WearSourceManual}).
					Return(service.WearEvent{WearCount: 4}, nil)
			},
			wantJSON: []string{`"wear_count":4`, `"worn_on":"2026-12-18"`},
		},
		{
			name:   "log wear rejects future",
			scopes: writeScope,
			tool:   "log_wear", args: fmt.Sprintf(`{"item_id":%q,"date":"2026-12-25"}`, itemID),
			wantError: "can't be in the future",
		},
		{
			name:   "create outfit checks items belong to user first",
			scopes: writeScope,
			tool:   "create_outfit", args: fmt.Sprintf(`{"item_ids":[%q]}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name:   "create outfit for token user",
			scopes: writeScope,
			tool:   "create_outfit", args: fmt.Sprintf(`{"name":"Office","item_ids":[%q],"seasons":["winter"]}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				env.outfits.EXPECT().CreateOutfit(mock.Anything, userID, service.CreateOutfitInput{Name: "Office", Seasons: []string{"winter"}, ItemIDs: []uuid.UUID{itemID}}).
					Return(service.Outfit{ID: outfitID, Name: "Office"}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, outfitID)},
		},
		{
			name:   "set calendar day passes today",
			scopes: writeScope,
			tool:   "set_calendar_day", args: fmt.Sprintf(`{"date":"2026-12-20","outfit_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.calendar.EXPECT().SetOutfitDay(mock.Anything, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), today, outfitID).
					Return(service.OutfitDay{Day: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), OutfitID: outfitID, Status: service.OutfitDayPlanned}, nil)
			},
			wantJSON: []string{`"status":"planned"`},
		},
		{
			name:   "add product to wishlist needs url",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"product","name":"Boots"}`,
			wantError: "a product needs a url",
		},
		{
			name:   "set favourite outfit",
			scopes: writeScope,
			tool:   "set_favourite", args: fmt.Sprintf(`{"kind":"outfit","id":%q,"favourite":true}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().SetFavourite(mock.Anything, outfitID, true).Return(service.Outfit{}, nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name:   "archive item patches only the given fields",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"why":"","note":"  sold on Vinted "}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().UpdateArchiveDetails(mock.Anything, service.UpdateArchiveDetailsInput{ItemID: itemID, Why: new(""), Note: new("  sold on Vinted ")}).
					Return(service.Item{ID: itemID, Archived: true}, nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name:   "archive item with every field",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(
				`{"id":%q,"note":"Vinted","destination":"sold","why":"doesnt_fit","amount":"35.00","currency":"gbp","left_on":"2026-12-03"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().UpdateArchiveDetails(mock.Anything, service.UpdateArchiveDetailsInput{
					ItemID: itemID, Note: new("Vinted"), Destination: new("sold"), Why: new("doesnt_fit"), Amount: new("35.00"), Currency: new("GBP"), LeftOn: new("2026-12-03"),
				}).Return(service.Item{ID: itemID, Archived: true}, nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name:   "archive item invalid destination",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"destination":"eaten"}`, itemID),
			wantError: "invalid input: destination must be one of: sold, donated",
		},
		{
			name:   "archive item invalid why",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"why":"bored"}`, itemID),
			wantError: "invalid input: why must be one of",
		},
		{
			name:   "archive item amount on lost",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"destination":"lost","amount":"10"}`, itemID),
			wantError: "invalid input: only sold or returned items have an amount",
		},
		{
			name:   "archive item bad amount",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"amount":"ten"}`, itemID),
			wantError: "invalid input: amount must be a positive amount",
		},
		{
			name:   "archive item bad date",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"left_on":"03/12/2026"}`, itemID),
			wantError: "is not a YYYY-MM-DD date",
		},
		{
			name:   "archive item service rule becomes invalid input",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"amount":"10"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().UpdateArchiveDetails(mock.Anything, service.UpdateArchiveDetailsInput{ItemID: itemID, Amount: new("10")}).
					Return(service.Item{}, fmt.Errorf("%w: currency required", service.ErrInvalidArchiveDetails))
			},
			wantError: "currency required",
		},
		{
			name: "archive item without write scope",
			tool: "archive_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name:   "archive item bad id",
			scopes: writeScope,
			tool:   "archive_item", args: `{"id":"nope"}`,
			wantError: "is not a valid id",
		},
		{
			name:   "archive item note too long",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q,"note":%q}`, itemID, strings.Repeat("x", 201)),
			wantError: "note must be at most 200 characters",
		},
		{
			name:   "archive item not found",
			scopes: writeScope,
			tool:   "archive_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().UpdateArchiveDetails(mock.Anything, service.UpdateArchiveDetailsInput{ItemID: itemID}).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name: "get item includes archive details when archived",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				left := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Coat", Archived: true, ArchivedNote: "Vinted", Archive: service.ArchiveDetails{
					Destination: "sold", Why: "upgraded", Amount: &service.Money{Minor: 3500, Currency: "GBP"}, LeftOn: &left,
				}}, nil)
			},
			wantJSON: []string{`"archive":{"amount":"35.00","currency":"GBP","destination":"sold","left_on":"2026-12-03","note":"Vinted","why":"upgraded"}`},
		},
		{
			name: "get item has no archive when active",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Coat"}, nil)
			},
			wantJSON: []string{`"name":"Coat"`},
			wantNot:  []string{`"archive"`},
		},
		{
			name: "search items by destination",
			tool: "search_items", args: `{"archived":true,"destination":"none"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Archived: true, Destination: "none"}).
					Return([]service.Item{{ID: itemID, Name: "Old tee", Archived: true}}, nil)
			},
			wantJSON: []string{`"total":1`, `"archive":{}`},
		},
		{
			name: "search items rejects an unknown destination",
			tool: "search_items", args: `{"archived":true,"destination":"eaten"}`,
			wantError: "destination must be one of",
		},
		{
			name:   "unarchive item",
			scopes: writeScope,
			tool:   "unarchive_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemArchived(mock.Anything, service.SetItemArchivedInput{ItemID: itemID}).Return(service.Item{ID: itemID}, nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name: "unarchive item without write scope",
			tool: "unarchive_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name:   "unarchive item bad id",
			scopes: writeScope,
			tool:   "unarchive_item", args: `{"id":""}`,
			wantError: "is not a valid id",
		},
		{
			name:   "unarchive item not found",
			scopes: writeScope,
			tool:   "unarchive_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemArchived(mock.Anything, service.SetItemArchivedInput{ItemID: itemID}).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name:   "set item formality",
			scopes: writeScope,
			tool:   "set_item_formality", args: fmt.Sprintf(`{"id":%q,"formality":"Smart casual"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemFormality(mock.Anything, itemID, "smart_casual").
					Return(service.Item{ID: itemID, Name: "Chinos", Category: "Bottoms", Formality: "smart_casual"}, nil)
			},
			wantJSON: []string{`"formality":"smart_casual"`, `"name":"Chinos"`},
		},
		{
			name:   "clear item formality",
			scopes: writeScope,
			tool:   "set_item_formality", args: fmt.Sprintf(`{"id":%q,"formality":""}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemFormality(mock.Anything, itemID, "").Return(service.Item{ID: itemID, Name: "Chinos"}, nil)
			},
			wantJSON: []string{`"name":"Chinos"`},
		},
		{
			name:   "set item formality invalid value",
			scopes: writeScope,
			tool:   "set_item_formality", args: fmt.Sprintf(`{"id":%q,"formality":"black tie"}`, itemID),
			wantError: "formality must be one of: casual, smart_casual, smart, formal",
		},
		{
			name: "set item formality without write scope",
			tool: "set_item_formality", args: fmt.Sprintf(`{"id":%q,"formality":"smart"}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name:   "set item formality not found",
			scopes: writeScope,
			tool:   "set_item_formality", args: fmt.Sprintf(`{"id":%q,"formality":"smart"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().SetItemFormality(mock.Anything, itemID, "smart").Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name: "search items by formality",
			tool: "search_items", args: `{"formality":"Smart"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Formality: "smart"}).
					Return([]service.Item{{ID: itemID, Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: "Suit", Formality: "smart"}}, nil)
			},
			wantJSON: []string{`"formality":"smart"`, `"outerwear_type":"Suit"`},
		},
		{
			name: "search items without formality",
			tool: "search_items", args: `{"formality":"none"}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Formality: "none"}).Return(nil, nil)
			},
			wantJSON: []string{`"total":0`},
		},
		{
			name: "search items unknown formality",
			tool: "search_items", args: `{"formality":"gala"}`,
			wantError: "formality must be one of: casual, smart_casual, smart, formal, none",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}

			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})
			result := env.callTool(t, token, tt.tool, tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			for _, want := range tt.wantJSON {
				assert.Contains(t, string(raw), want)
			}
			for _, not := range tt.wantNot {
				assert.NotContains(t, string(raw), not)
			}
		})
	}
}

func TestUnitMCPToolsSetIdentity(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	env := newTestEnv(t)
	env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID, Email: "ada@example.com"}, nil)
	env.wantsR.EXPECT().ListWants(mock.Anything).RunAndReturn(func(ctx context.Context) ([]service.Want, error) {
		user := identity.GetFromContext(ctx)
		assert.True(t, user.IsAuthenticated)
		assert.Equal(t, userID, user.UserID)
		return nil, nil
	})

	token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})
	result := env.callTool(t, token, "list_wishlist", `{}`)
	require.False(t, result.IsError, textOf(result))
}

type testEnv struct {
	t        *testing.T
	provider *gothreadstest.TestOIDCProvider
	handler  transportmcp.Handler
	users    *mocks.MockUserLookup
	items    *mocks.MockItemService
	outfits  *mocks.MockOutfitService
	calendar *mocks.MockCalendarService
	wear     *mocks.MockWearService
	wantsR   *mocks.MockWishlistReader
	wantsW   *mocks.MockWishlistWriter
	weather  *mocks.MockWeatherService
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := &testEnv{
		t:        t,
		provider: gothreadstest.NewTestOIDCProvider(t, resourceURL),
		users:    mocks.NewMockUserLookup(t),
		items:    mocks.NewMockItemService(t),
		outfits:  mocks.NewMockOutfitService(t),
		calendar: mocks.NewMockCalendarService(t),
		wear:     mocks.NewMockWearService(t),
		wantsR:   mocks.NewMockWishlistReader(t),
		wantsW:   mocks.NewMockWishlistWriter(t),
		weather:  mocks.NewMockWeatherService(t),
	}

	scopes := transportmcp.Scopes{Read: readScope, Write: writeScope}
	server := transportmcp.NewServer(transportmcp.NewServerInput{
		Logger: logger, Version: "test", Scopes: scopes,
		Items: env.items, Outfits: env.outfits, Calendar: env.calendar, Wear: env.wear,
		WishlistReader: env.wantsR, WishlistWriter: env.wantsW, Weather: env.weather,
		Now: func() time.Time { return time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC) },
	})
	verifier := transportmcp.NewVerifier(transportmcp.NewVerifierInput{
		Logger:    logger,
		Verifier:  env.oidcVerifier(t),
		Users:     env.users,
		Audiences: []string{resourceURL},
		Scopes:    scopes,
	})
	handler, err := transportmcp.NewHandler(transportmcp.NewHandlerInput{
		Logger: logger, Server: server, Verifier: verifier,
		ResourceURL: resourceURL, IssuerURL: env.provider.Issuer(), Scopes: scopes,
	})
	require.NoError(t, err)
	env.handler = handler
	return env
}

func (env *testEnv) oidcVerifier(t *testing.T) *oidc.IDTokenVerifier {
	t.Helper()

	provider, err := oidc.NewProvider(t.Context(), env.provider.Issuer())
	require.NoError(t, err)
	return provider.Verifier(&oidc.Config{SkipClientIDCheck: true})
}

func (env *testEnv) post(t *testing.T, token, body string) *http.Response {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	if token != "" {
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	}
	w := httptest.NewRecorder()
	env.handler.MCP.ServeHTTP(w, req)
	return w.Result()
}

func (env *testEnv) callTool(t *testing.T, token, tool, args string) mcp.CallToolResult {
	t.Helper()

	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args)
	resp := env.post(t, token, body)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var rpc struct {
		Result mcp.CallToolResult `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &rpc), string(raw))
	require.Nil(t, rpc.Error, string(raw))
	return rpc.Result
}

func textOf(result mcp.CallToolResult) string {
	var parts []string
	for _, c := range result.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}
