package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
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
	"gothreads/internal/service/outfitformula"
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

func TestUnitMCPHostHeader(t *testing.T) {
	t.Parallel()

	loopback := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8556}
	public := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 8556}

	tests := []struct {
		name       string
		localAddr  net.Addr
		host       string
		wantStatus int
	}{
		{name: "resource host behind a loopback proxy", localAddr: loopback, host: "wardrobe.example.com", wantStatus: http.StatusOK},
		{name: "localhost on loopback", localAddr: loopback, host: "localhost:8556", wantStatus: http.StatusOK},
		{name: "other host on loopback is rebinding", localAddr: loopback, host: "evil.example", wantStatus: http.StatusForbidden},
		{name: "any host on a public listener", localAddr: public, host: "evil.example", wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: uuid.Must(uuid.NewV7()), Name: "Ada"}, nil).Maybe()
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})
			ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, tt.localAddr)

			resp := env.postWith(ctx, t, postInput{Host: tt.host, Token: token, Body: `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`})

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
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
	repairID := uuid.Must(uuid.NewV7())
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
				env.outfits.EXPECT().SuggestSavedForDay(mock.Anything, service.SuggestForDayInput{Day: today, PrecipChance: 80, Limit: 3}).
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
			name:   "log wear today in the location's zone",
			scopes: writeScope,
			tool:   "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.zone = "Pacific/Auckland"
				env.wear.EXPECT().LogWear(mock.Anything, service.CreateWearEventInput{ItemID: itemID, WornOn: today.AddDate(0, 0, 1), Source: service.WearSourceManual}).
					Return(service.WearEvent{WearCount: 5}, nil)
			},
			wantJSON: []string{`"wear_count":5`, `"worn_on":"2026-12-19"`},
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
			name:   "create outfit reports reuse of the saved outfit",
			scopes: writeScope,
			tool:   "create_outfit", args: fmt.Sprintf(`{"name":"Copy","item_ids":[%q]}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				env.outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).
					Return(service.Outfit{ID: outfitID, Name: "Office", Reused: true}, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, outfitID), `"name":"Office"`, `"reused":true`, `"message":`},
		},
		{
			name:   "set calendar day passes today",
			scopes: writeScope,
			tool:   "set_calendar_day", args: fmt.Sprintf(`{"date":"2026-12-20","outfit_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.calendar.EXPECT().SetOutfitDay(mock.Anything, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), today, outfitID).
					Return(service.OutfitDay{Day: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), OutfitID: outfitID, Status: service.OutfitDayPlanned}, nil)
			},
			wantJSON: []string{`"status":"planned"`, `"is_main":false`},
		},
		{
			name:   "set calendar day reports the main outfit",
			scopes: writeScope,
			tool:   "set_calendar_day", args: fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.calendar.EXPECT().SetOutfitDay(mock.Anything, today, today, outfitID).
					Return(service.OutfitDay{Day: today, OutfitID: outfitID, Status: service.OutfitDayWorn, Main: true}, nil)
			},
			wantJSON: []string{`"status":"worn"`, `"is_main":true`},
		},
		{
			name:   "clear calendar day without an outfit clears the main one",
			scopes: writeScope,
			tool:   "clear_calendar_day", args: `{"date":"2026-12-18"}`,
			setup: func(env *testEnv) {
				env.calendar.EXPECT().ClearOutfitDay(mock.Anything, today).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name:   "clear calendar day with an outfit removes only that outfit",
			scopes: writeScope,
			tool:   "clear_calendar_day", args: fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.calendar.EXPECT().ClearOutfitFromDay(mock.Anything, today, outfitID).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name:   "clear calendar day with an outfit not on the day",
			scopes: writeScope,
			tool:   "clear_calendar_day", args: fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.calendar.EXPECT().ClearOutfitFromDay(mock.Anything, today, outfitID).Return(service.ErrOutfitDayNotFound)
			},
			wantError: "no planned outfit for day",
		},
		{
			name:   "clear calendar day with a malformed outfit id",
			scopes: writeScope,
			tool:   "clear_calendar_day", args: `{"date":"2026-12-18","outfit_id":"nope"}`,
			wantError: "is not a valid id",
		},
		{
			name: "list insights returns the inbox cards",
			tool: "list_insights", args: `{}`,
			setup: func(env *testEnv) {
				env.insights.EXPECT().Inbox(mock.Anything).Return(service.InboxView{Cards: []service.Insight{
					{
						Key: "stuck_wash:2026-12-12", Rule: service.RuleStuckWash, Headline: "3 things have been in the wash for 6+ days", Evidence: "Oldest since Sat 12 Dec",
						Action: service.InsightAction{Label: "Mark all washed", Post: "/items/bulk"},
					},
					{
						Key: "spend_spike:2026-12", Rule: service.RuleSpendSpike, Headline: "December spend is 2.1× your average", Evidence: "£310 on 3 pieces",
						Action: service.InsightAction{Label: "See them", Href: "/wardrobe?sort=newest"},
					},
					{
						Key: "cold_snap:2026-12-27", Rule: service.RuleColdSnap, Headline: "Freezing on Sunday, down to −2°", Evidence: "Your warmest coat, the Navy Peacoat, is ready",
						LastCold: &service.ColdHistory{Day: time.Date(2025, 2, 12, 0, 0, 0, 0, time.UTC), LowC: -3, Items: []service.ItemRef{{Name: "Navy Peacoat"}}},
					},
				}}, nil)
			},
			wantJSON: []string{
				`"key":"stuck_wash:2026-12-12"`, `"rule":"stuck_wash"`, `"headline":"3 things have been in the wash for 6+ days"`, `"evidence":"Oldest since Sat 12 Dec"`,
				`"action_label":"Mark all washed"`, `"action_href":"/wardrobe?sort=newest"`, `"rule":"spend_spike"`,
				`"evidence":"Your warmest coat, the Navy Peacoat, is ready"`,
			},
			wantNot: []string{`"action_href":"/items/bulk"`, "Last time it was this cold", "last_cold", "2025-02-12"},
		},
		{
			name: "list insights with nothing to show",
			tool: "list_insights", args: `{}`,
			setup: func(env *testEnv) {
				env.insights.EXPECT().Inbox(mock.Anything).Return(service.InboxView{}, nil)
			},
			wantJSON: []string{`"insights":[]`},
		},
		{
			name: "list insights hides internal errors",
			tool: "list_insights", args: `{}`,
			setup: func(env *testEnv) {
				env.insights.EXPECT().Inbox(mock.Anything).Return(service.InboxView{}, fmt.Errorf("pq: secret dsn detail"))
			},
			wantError: "failed to run list_insights",
		},
		{
			name: "outfit gaps default to five rows with the saved ranking",
			tool: "get_outfit_gaps", args: `{}`,
			setup: func(env *testEnv) {
				rankedAt := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
				gaps := make([]service.Gap, 7)
				for i := range gaps {
					gaps[i] = service.Gap{Key: fmt.Sprintf("shoes::k%d", i), Slot: outfitformula.SlotShoes, Formality: "smart", NewOutfits: 10 - i, Name: "Smart shoes"}
				}
				gaps[0] = service.Gap{
					Key: "bottom:Navy:smart_casual", Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "smart_casual",
					NewOutfits: 14, AlsoIn: []string{"Grey"}, Wanted: true, Name: "Navy chinos", Reason: "Goes with every top.",
				}
				env.gaps.EXPECT().Gaps(mock.Anything, service.GapScope{UserID: userID}).
					Return(service.GapsResult{Gaps: gaps, Ranking: service.GapRankingState{Stale: true, RankedAt: &rankedAt}}, nil)
			},
			wantJSON: []string{
				`"key":"bottom:Navy:smart_casual"`, `"name":"Navy chinos"`, `"slot":"bottoms"`, `"swatch":"Navy"`, `"formality":"smart_casual"`,
				`"new_outfits":14`, `"also_works_in":["Grey"]`, `"wanted":true`, `"reason":"Goes with every top."`,
				`"ranking":{"ranked_at":"2026-12-17T09:00:00Z","stale":true}`, `"key":"shoes::k4"`,
			},
			wantNot: []string{`"key":"shoes::k5"`},
		},
		{
			name: "outfit gaps for a collection",
			tool: "get_outfit_gaps", args: fmt.Sprintf(`{"collection_id":%q,"limit":1}`, outfitID),
			setup: func(env *testEnv) {
				env.gaps.EXPECT().Gaps(mock.Anything, service.GapScope{UserID: userID, CollectionID: &outfitID}).
					Return(service.GapsResult{Gaps: []service.Gap{{Key: "shoes::smart", Slot: outfitformula.SlotShoes, Formality: "smart", NewOutfits: 3}}}, nil)
			},
			wantJSON: []string{`"key":"shoes::smart"`, `"new_outfits":3`},
		},
		{
			name: "outfit gaps for another user's collection",
			tool: "get_outfit_gaps", args: fmt.Sprintf(`{"collection_id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.gaps.EXPECT().Gaps(mock.Anything, service.GapScope{UserID: userID, CollectionID: &outfitID}).
					Return(service.GapsResult{}, service.ErrCollectionNotFound)
			},
			wantError: "collection not found",
		},
		{
			name: "outfit gaps with a malformed collection id",
			tool: "get_outfit_gaps", args: `{"collection_id":"nope"}`,
			wantError: "is not a valid id",
		},
		{
			name: "outfit gaps limit out of range",
			tool: "get_outfit_gaps", args: `{"limit":21}`,
			wantError: "limit must be between 1 and 20",
		},
		{
			name: "list wishlist adds swatch, formality and new outfits for core wants",
			tool: "list_wishlist", args: `{}`,
			setup: func(env *testEnv) {
				chinos := service.Want{ID: itemID, Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy"}
				scarf := service.Want{ID: outfitID, Kind: service.WantStyle, Name: "Scarf", Category: "Accessories"}
				env.wantsR.EXPECT().ListWants(mock.Anything).Return([]service.Want{chinos, scarf}, nil)
				env.gaps.EXPECT().WantNewOutfits(mock.Anything, chinos).Return(service.WantOutfits{NewOutfits: 6, UpperBound: true}, true, nil)
				env.gaps.EXPECT().WantNewOutfits(mock.Anything, scarf).Return(service.WantOutfits{}, false, nil)
			},
			wantJSON: []string{`"swatch":"Navy"`, `"new_outfits":6`, `"new_outfits_upper_bound":true`, `"name":"Scarf"}`},
		},
		{
			name:   "add to wishlist with swatch and formality",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Chinos","category":"Bottoms","swatch":"navy","formality":"Smart casual"}`,
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().CreateWant(mock.Anything, service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"}).
					Return(service.Want{ID: itemID, Kind: service.WantStyle, Name: "Chinos", Swatch: "Navy", Formality: "smart_casual"}, nil)
			},
			wantJSON: []string{`"swatch":"Navy"`, `"formality":"smart_casual"`},
		},
		{
			name:   "add to wishlist rejects an unknown swatch",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Chinos","swatch":"teal"}`,
			wantError: "swatch must be one of",
		},
		{
			name:   "add to wishlist rejects an unknown formality",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Chinos","formality":"black tie"}`,
			wantError: "formality must be one of",
		},
		{
			name:   "add to wishlist normalises the category case",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Jumper","category":"tops"}`,
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().CreateWant(mock.Anything, service.CreateWantInput{Kind: service.WantStyle, Name: "Jumper", Category: "Tops"}).
					Return(service.Want{ID: itemID, Kind: service.WantStyle, Name: "Jumper", Category: "Tops"}, nil)
			},
			wantJSON: []string{`"category":"Tops"`},
		},
		{
			name:   "add to wishlist rejects an unknown category",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Jumper","category":"Knitwear"}`,
			wantError: "category must be one of: Tops, Bottoms, Shoes, Outerwear, Accessories, Dresses",
		},
		{
			name:   "add to wishlist passes the service category error through",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: `{"kind":"style","name":"Jumper","category":"Tops"}`,
			setup: func(env *testEnv) {
				env.wantsW.EXPECT().CreateWant(mock.Anything, mock.Anything).Return(service.Want{}, fmt.Errorf("wrapped: %w", service.ErrInvalidWantCategory))
			},
			wantError: "invalid input: wrapped: category must be one of",
		},
		{
			name:   "add to wishlist rejects a long brand",
			scopes: writeScope,
			tool:   "add_to_wishlist", args: fmt.Sprintf(`{"kind":"style","name":"Jumper","brand":%q}`, strings.Repeat("b", 101)),
			wantError: "field too long",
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
			name: "get item includes net cost with exclusions",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID: itemID, Name: "Boots", WearCount: 10, Archived: true, Price: &service.Money{Minor: 8000, Currency: "GBP"},
					RepairCosts: []service.RepairCost{
						{Total: service.Money{Minor: 2500, Currency: "GBP"}, Repairs: 1},
						{Total: service.Money{Minor: 1200, Currency: "EUR"}, Repairs: 1},
					},
					Archive: service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 3000, Currency: "GBP"}},
				}, nil)
			},
			wantJSON: []string{`"net_cost":{"currency":"GBP","excluded":["1 repair in EUR not included"],"net":"75.00","per_wear":"7.50","price":"80.00","profit":false,"recovered":"30.00","repairs":"25.00"}`},
		},
		{
			name: "get item shows a profit",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID: itemID, Name: "Coat", Archived: true, Price: &service.Money{Minor: 3000, Currency: "GBP"},
					Archive: service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 4500, Currency: "GBP"}},
				}, nil)
			},
			wantJSON: []string{`"net":"-15.00"`, `"profit":true`},
			wantNot:  []string{`"per_wear"`},
		},
		{
			name: "get item leaves out net cost without a price",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID: itemID, Name: "Gift", RepairCosts: []service.RepairCost{{Total: service.Money{Minor: 2500, Currency: "GBP"}, Repairs: 1}},
				}, nil)
			},
			wantJSON: []string{`"name":"Gift"`},
			wantNot:  []string{`"net_cost"`},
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
			name: "search items finds items missing every listed field",
			tool: "search_items", args: `{"missing":["size","Photo","materials"]}`,
			setup: func(env *testEnv) {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Missing: []service.MissingField{service.MissingSize, service.MissingPhoto, service.MissingMaterials}}).
					Return([]service.Item{{ID: itemID, Name: "Grey Tee"}}, nil)
			},
			wantJSON: []string{`"total":1`, `"name":"Grey Tee"`},
		},
		{
			name: "search items rejects an unknown missing field",
			tool: "search_items", args: `{"missing":["size","price"]}`,
			wantError: `unknown missing field: "price"; missing takes size, photo, materials`,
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
		{
			name:   "log repair away returns affected days",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"away","kind":"alteration","description":"Hem","cost":"25","due_on":"2026-12-22"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Price: &service.Money{Minor: 9000, Currency: "GBP"}}, nil)
				due := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
				env.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{
					ItemID: itemID, Mode: "away", Kind: "alteration", Description: "Hem", Cost: &service.Money{Minor: 2500, Currency: "GBP"}, DueOn: &due,
				}).Return(service.Repair{ID: repairID, ItemID: itemID, Kind: "alteration", Description: "Hem", DroppedOn: &today, DueOn: &due, Cost: &service.Money{Minor: 2500, Currency: "GBP"}}, nil)
				env.repairs.EXPECT().RepairConflicts(mock.Anything, service.RepairConflictsInput{ItemID: itemID, From: &today, Until: &due}).
					Return([]service.RepairConflict{{Date: &due, Kind: service.RepairConflictCalendar, Label: "Tue 22 Dec · Office"}}, nil)
			},
			wantJSON: []string{`"cost":"25.00"`, `"currency":"GBP"`, `"open":true`, `"affected_days":[{"date":"2026-12-22","kind":"calendar","label":"Tue 22 Dec · Office"}]`},
		},
		{
			name:   "log repair done has no affected days",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"done","kind":"care","description":"Polish","done_by":"Me"}`, itemID),
			setup: func(env *testEnv) {
				env.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{ItemID: itemID, Mode: "done", Kind: "care", Description: "Polish", DoneBy: "Me"}).
					Return(service.Repair{ID: repairID, ItemID: itemID, Kind: "care", Description: "Polish", DoneOn: &today}, nil)
			},
			wantJSON: []string{`"open":false`, `"done_on":"2026-12-18"`},
			wantNot:  []string{`affected_days`},
		},
		{
			name: "log repair without write scope",
			tool: "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"away","kind":"repair","description":"Zip"}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name:   "log repair rejects an unknown kind",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"away","kind":"magic","description":"Zip"}`, itemID),
			wantError: "kind must be one of: alteration, repair",
		},
		{
			name:   "log repair rejects a bad date",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"away","kind":"repair","description":"Zip","due_on":"next week"}`, itemID),
			wantError: "is not a YYYY-MM-DD date",
		},
		{
			name:   "log repair rejects a future drop-off",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"away","kind":"repair","description":"Zip","dropped_on":"2027-01-10"}`, itemID),
			setup: func(env *testEnv) {
				env.repairs.EXPECT().LogRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrRepairDateInFuture)
			},
			wantError: "repair date is in the future",
		},
		{
			name:   "log repair cost needs a currency when the item has no price",
			scopes: writeScope,
			tool:   "log_repair", args: fmt.Sprintf(`{"item_id":%q,"mode":"done","kind":"repair","description":"Zip","cost":"10"}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
			},
			wantError: "currency is required",
		},
		{
			name:   "complete repair",
			scopes: writeScope,
			tool:   "complete_repair", args: fmt.Sprintf(`{"id":%q,"cost":"25","currency":"gbp","done_by":"Tailor Joe"}`, repairID),
			setup: func(env *testEnv) {
				by := "Tailor Joe"
				env.repairs.EXPECT().CompleteRepair(mock.Anything, service.CompleteRepairInput{ID: repairID, Cost: &service.Money{Minor: 2500, Currency: "GBP"}, DoneBy: &by}).
					Return(service.Repair{ID: repairID, Kind: "alteration", Description: "Hem", DoneOn: &today, DoneBy: by}, nil)
			},
			wantJSON: []string{`"open":false`, `"done_by":"Tailor Joe"`},
		},
		{
			name:   "complete an already done repair",
			scopes: writeScope,
			tool:   "complete_repair", args: fmt.Sprintf(`{"id":%q}`, repairID),
			setup: func(env *testEnv) {
				env.repairs.EXPECT().CompleteRepair(mock.Anything, service.CompleteRepairInput{ID: repairID}).Return(service.Repair{}, service.ErrRepairAlreadyDone)
			},
			wantError: "invalid input: repair is already done",
		},
		{
			name: "complete repair without write scope",
			tool: "complete_repair", args: fmt.Sprintf(`{"id":%q}`, repairID),
			wantError: "lacks the write scope",
		},
		{
			name: "list colour overrides",
			tool: "list_colour_overrides", args: `{}`,
			setup: func(env *testEnv) {
				env.colours.EXPECT().List(mock.Anything).Return([]service.ColourOverride{{A: "Black", B: "Navy", Verdict: "fine", Default: outfitformula.LevelOK}}, nil)
			},
			wantJSON: []string{`"overrides":[{"a":"Black","b":"Navy","default":"ok","verdict":"fine"}]`},
		},
		{
			name:   "set colour override normalises input",
			scopes: writeScope,
			tool:   "set_colour_override", args: `{"a":"red","b":"Green","verdict":"Fine"}`,
			setup: func(env *testEnv) {
				env.colours.EXPECT().Set(mock.Anything, service.SetColourOverrideInput{UserID: userID, A: "Red", B: "Green", Verdict: "fine"}).
					Return(service.ColourOverride{A: "Green", B: "Red", Verdict: "fine", Default: outfitformula.LevelClash}, nil)
			},
			wantJSON: []string{`"override":{"a":"Green","b":"Red","default":"clash","verdict":"fine"}`},
		},
		{
			name:   "set colour override names the bad swatch",
			scopes: writeScope,
			tool:   "set_colour_override", args: `{"a":"Teal","b":"Navy","verdict":"fine"}`,
			wantError: `unknown swatch "Teal"`,
		},
		{
			name:   "set colour override rejects two patterns",
			scopes: writeScope,
			tool:   "set_colour_override", args: `{"a":"Pattern","b":"stripes","verdict":"clash"}`,
			wantError: "two patterns (Pattern + Stripes) can't be overridden",
		},
		{
			name:   "set colour override rejects a bad verdict",
			scopes: writeScope,
			tool:   "set_colour_override", args: `{"a":"Navy","b":"Black","verdict":"ok"}`,
			wantError: "verdict must be clash or fine",
		},
		{
			name: "set colour override without write scope",
			tool: "set_colour_override", args: `{"a":"Navy","b":"Black","verdict":"fine"}`,
			wantError: "write scope",
		},
		{
			name:   "remove colour override",
			scopes: writeScope,
			tool:   "remove_colour_override", args: `{"a":"Navy","b":"Black"}`,
			setup: func(env *testEnv) {
				env.colours.EXPECT().Remove(mock.Anything, "Navy", "Black").Return(nil)
			},
			wantJSON: []string{`"removed":true`},
		},
		{
			name:   "remove colour override store error is hidden",
			scopes: writeScope,
			tool:   "remove_colour_override", args: `{"a":"Navy","b":"Black"}`,
			setup: func(env *testEnv) {
				env.colours.EXPECT().Remove(mock.Anything, "Navy", "Black").Return(assert.AnError)
			},
			wantError: "failed to run remove_colour_override",
		},
		{
			name: "remove colour override without write scope",
			tool: "remove_colour_override", args: `{"a":"Navy","b":"Black"}`,
			wantError: "write scope",
		},
		{
			name: "list open repairs flags overdue",
			tool: "list_open_repairs", args: `{}`,
			setup: func(env *testEnv) {
				open, due := true, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
				env.repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{Open: &open}).
					Return([]service.Repair{{ID: repairID, ItemID: itemID, ItemName: "Blazer", Kind: "alteration", Description: "Hem", DroppedOn: &due, DueOn: &due}}, nil)
			},
			wantJSON: []string{`"item_name":"Blazer"`, `"overdue":true`, fmt.Sprintf(`"item_id":%q`, itemID)},
		},
		{
			name: "repair spend defaults to this year",
			tool: "repair_spend", args: `{}`,
			setup: func(env *testEnv) {
				env.repairs.EXPECT().YearSpend(mock.Anything, 2026).Return(service.RepairYearSpend{
					Year: 2026, Currency: "GBP", Total: service.Money{Minor: 15700, Currency: "GBP"}, Jobs: 5, Months: [12]int64{5: 15700},
					Shops:   []service.RepairShopSpend{{Name: "Tailor Joe", Total: service.Money{Minor: 15700, Currency: "GBP"}, Jobs: 5}},
					Pending: service.Money{Minor: 13000, Currency: "GBP"}, PendingJobs: 2, OtherCurrencies: []string{"EUR"},
				}, nil)
			},
			wantJSON: []string{
				`"spent":"157.00"`, `"months":[{"month":"June","spent":"157.00"}]`, `"shops":[{"jobs":5,"shop":"Tailor Joe","spent":"157.00"}]`,
				`"pending":"130.00"`, `"pending_jobs":2`, `"other_currencies":["EUR"]`,
			},
		},
		{
			name: "repair spend with nothing logged",
			tool: "repair_spend", args: `{"year":2025}`,
			setup: func(env *testEnv) {
				env.repairs.EXPECT().YearSpend(mock.Anything, 2025).Return(service.RepairYearSpend{Year: 2025}, nil)
			},
			wantJSON: []string{`"year":2025`, `"jobs":0`},
			wantNot:  []string{`"spent"`},
		},
		{
			name: "repair spend rejects a bad year",
			tool: "repair_spend", args: `{"year":20}`,
			wantError: "year must be between",
		},
		{
			name: "get item includes repairs and at repair",
			tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, itemID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Blazer", AtRepair: true}, nil)
				env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return([]service.Repair{
					{ID: repairID, Kind: "alteration", Description: "Hem", DroppedOn: &today, Photos: []service.RepairPhoto{{ImageURL: "/images/secret.png"}}},
				}, nil)
			},
			wantJSON: []string{`"at_repair":true`, `"repairs":[{`, `"photos":1`},
			wantNot:  []string{`secret.png`},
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
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, mock.Anything).Return(nil, nil).Maybe()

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

func TestUnitMCPWriteToolsDuringImport(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
	}{
		{name: "log_wear is blocked", tool: "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, itemID), wantError: "import in progress"},
		{name: "update_wishlist is blocked", tool: "update_wishlist", args: fmt.Sprintf(`{"id":%q,"name":"Loafers"}`, itemID), wantError: "import in progress"},
		{name: "delete_wishlist is blocked", tool: "delete_wishlist", args: fmt.Sprintf(`{"id":%q}`, itemID), wantError: "import in progress"},
		{name: "create_item is blocked", tool: "create_item", args: `{"name":"Grey tee","category":"Tops"}`, wantError: "import in progress"},
		{name: "update_outfit is blocked", tool: "update_outfit", args: fmt.Sprintf(`{"id":%q,"name":"Office"}`, itemID), wantError: "import in progress"},
		{name: "update_item is blocked", tool: "update_item", args: fmt.Sprintf(`{"id":%q,"name":"Grey tee"}`, itemID), wantError: "import in progress"},
		{name: "import_item_from_url is blocked", tool: "import_item_from_url", args: `{"url":"https://shop.example.com/loafers"}`, wantError: "import in progress"},
		{name: "update_taste_profile is blocked", tool: "update_taste_profile", args: `{"bullets":["Navy"]}`, wantError: "import in progress"},
		{name: "add_item_copies is blocked", tool: "add_item_copies", args: fmt.Sprintf(`{"item_id":%q,"count":1}`, itemID), wantError: "import in progress"},
		{name: "delete_outfit is blocked", tool: "delete_outfit", args: fmt.Sprintf(`{"id":%q}`, itemID), wantError: "import in progress"},
		{name: "retry_import is blocked", tool: "retry_import", args: fmt.Sprintf(`{"id":%q}`, itemID), wantError: "import in progress"},
		{name: "mark_washed is blocked", tool: "mark_washed", args: fmt.Sprintf(`{"item_ids":[%q]}`, itemID), wantError: "import in progress"},
		{name: "delete_wear is blocked", tool: "delete_wear", args: fmt.Sprintf(`{"item_id":%q,"wear_id":%q}`, itemID, userID), wantError: "import in progress"},
		{name: "group_items_as_copies is blocked", tool: "group_items_as_copies", args: fmt.Sprintf(`{"item_ids":[%q,%q]}`, itemID, userID), wantError: "import in progress"},
		{
			name: "read tool still works", tool: "list_wishlist", args: `{}`,
			setup: func(env *testEnv) { env.wantsR.EXPECT().ListWants(mock.Anything).Return(nil, nil) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := buildTestEnv(t, false, true)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope + " " + writeScope})

			result := env.callTool(t, token, tt.tool, tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError)
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
		})
	}
}

func TestUnitMCPToolAnnotations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		tool            string
		wantDestructive bool
		wantOpenWorld   bool
	}{
		{tool: "delete_wishlist", wantDestructive: true},
		{tool: "import_item_from_url", wantOpenWorld: true},
		{tool: "update_item", wantDestructive: true, wantOpenWorld: true},
		{tool: "create_item", wantOpenWorld: true},
		{tool: "update_outfit"},
		{tool: "add_item_copies"},
		{tool: "group_items_as_copies", wantDestructive: true},
		{tool: "retry_import", wantOpenWorld: true},
		{tool: "set_item_cover"},
		{tool: "delete_item_photo", wantDestructive: true},
		{tool: "mark_washed"},
		{tool: "set_in_wash"},
		{tool: "delete_wear", wantDestructive: true},
		{tool: "delete_outfit", wantDestructive: true},
	}

	env := newTestEnv(t)
	env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: uuid.Must(uuid.NewV7())}, nil)
	token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})

	resp := env.post(t, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)

	require.Equal(t, http.StatusOK, resp.StatusCode)
	var rpc struct {
		Result mcp.ListToolsResult `json:"result"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&rpc))
	annotations := make(map[string]*mcp.ToolAnnotations, len(rpc.Result.Tools))
	for _, tool := range rpc.Result.Tools {
		annotations[tool.Name] = tool.Annotations
	}
	for _, tt := range tests {
		got := annotations[tt.tool]
		require.NotNil(t, got, tt.tool)
		require.NotNil(t, got.DestructiveHint, tt.tool)
		require.NotNil(t, got.OpenWorldHint, tt.tool)
		assert.Equal(t, tt.wantDestructive, *got.DestructiveHint, tt.tool)
		assert.Equal(t, tt.wantOpenWorld, *got.OpenWorldHint, tt.tool)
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
	t           *testing.T
	provider    *gothreadstest.TestOIDCProvider
	handler     transportmcp.Handler
	users       *mocks.MockUserLookup
	items       *mocks.MockItemService
	outfits     *mocks.MockOutfitService
	calendar    *mocks.MockCalendarService
	wear        *mocks.MockWearService
	wantsR      *mocks.MockWishlistReader
	wantsW      *mocks.MockWishlistWriter
	weather     *mocks.MockWeatherService
	repairs     *mocks.MockRepairService
	colours     *mocks.MockColourOverrideService
	collections *mocks.MockCollectionService
	gaps        *mocks.MockGapsService
	insights    *mocks.MockInsightsService
	taste       *mocks.MockTasteService
	trips       *mocks.MockTripService
	visual      *mocks.MockVisualSearch
	imports     *mocks.MockImportLock
	timezones   *mocks.MockTimezoneReader
	images      *mocks.MockImageFetcher
	zone        string

	productImports *mocks.MockProductImportService
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWith(t, false)
}

func newTestEnvWith(t *testing.T, visualOn bool) *testEnv {
	t.Helper()
	return buildTestEnv(t, visualOn, false)
}

func buildTestEnv(t *testing.T, visualOn, importRunning bool) *testEnv {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := &testEnv{
		t:           t,
		provider:    gothreadstest.NewTestOIDCProvider(t, resourceURL),
		users:       mocks.NewMockUserLookup(t),
		items:       mocks.NewMockItemService(t),
		outfits:     mocks.NewMockOutfitService(t),
		calendar:    mocks.NewMockCalendarService(t),
		wear:        mocks.NewMockWearService(t),
		wantsR:      mocks.NewMockWishlistReader(t),
		wantsW:      mocks.NewMockWishlistWriter(t),
		weather:     mocks.NewMockWeatherService(t),
		repairs:     mocks.NewMockRepairService(t),
		colours:     mocks.NewMockColourOverrideService(t),
		collections: mocks.NewMockCollectionService(t),
		gaps:        mocks.NewMockGapsService(t),
		insights:    mocks.NewMockInsightsService(t),
		taste:       mocks.NewMockTasteService(t),
		trips:       mocks.NewMockTripService(t),
		imports:     mocks.NewMockImportLock(t),
		timezones:   mocks.NewMockTimezoneReader(t),
		images:      mocks.NewMockImageFetcher(t),

		productImports: mocks.NewMockProductImportService(t),
	}
	env.imports.EXPECT().Running(mock.Anything).Return(importRunning, nil).Maybe()
	env.timezones.EXPECT().LocationTimezone(mock.Anything).RunAndReturn(func(context.Context) (string, error) { return env.zone, nil }).Maybe()

	scopes := transportmcp.Scopes{Read: readScope, Write: writeScope}
	serverInput := transportmcp.NewServerInput{
		Logger: logger, Version: "test", Scopes: scopes,
		Items: env.items, Outfits: env.outfits, Calendar: env.calendar, Wear: env.wear,
		WishlistReader: env.wantsR, WishlistWriter: env.wantsW, Weather: env.weather, Repairs: env.repairs,
		Colours: env.colours, Collections: env.collections, Gaps: env.gaps, Insights: env.insights, Taste: env.taste, Trips: env.trips, Imports: env.imports, Timezones: env.timezones,
		ProductImports: env.productImports, Images: env.images,
		Now: func() time.Time { return time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC) },
	}
	if visualOn {
		env.visual = mocks.NewMockVisualSearch(t)
		serverInput.Visual = env.visual
	}
	server := transportmcp.NewServer(serverInput)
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
	return env.postWith(t.Context(), t, postInput{Token: token, Body: body})
}

type postInput struct {
	Host  string
	Token string
	Body  string
}

func (env *testEnv) postWith(ctx context.Context, t *testing.T, in postInput) *http.Response {
	t.Helper()

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp", strings.NewReader(in.Body))
	if in.Host != "" {
		req.Host = in.Host
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	if in.Token != "" {
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", in.Token))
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
