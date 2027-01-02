package mcp_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	transportmcp "gothreads/internal/transport/mcp"
)

func TestIntegrationMCPUserIsolation(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	alice := env.createUser(t, "alice")
	bob := env.createUser(t, "bob")
	aliceItem := env.createItem(t, alice, "Alice linen shirt")
	bobItem := env.createItem(t, bob, "Bob wool coat")

	tests := []struct {
		name      string
		sub       string
		scopes    string
		tool      string
		args      string
		wantError string
		wantJSON  []string
		notJSON   []string
	}{
		{
			name: "search only sees own items",
			sub:  "alice", tool: "search_items", args: `{}`,
			wantJSON: []string{"Alice linen shirt"},
			notJSON:  []string{"Bob wool coat"},
		},
		{
			name: "cannot read another user's item",
			sub:  "alice", tool: "get_item", args: fmt.Sprintf(`{"id":%q}`, bobItem.ID),
			wantError: "item not found",
		},
		{
			name:   "cannot log wear on another user's item",
			sub:    "alice",
			scopes: writeScope,
			tool:   "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, bobItem.ID),
			wantError: "item not found",
		},
		{
			name:   "cannot build outfit from another user's item",
			sub:    "alice",
			scopes: writeScope,
			tool:   "create_outfit", args: fmt.Sprintf(`{"item_ids":[%q,%q]}`, aliceItem.ID, bobItem.ID),
			wantError: "item not found",
		},
		{
			name:   "cannot update another user's item",
			sub:    "alice",
			scopes: writeScope,
			tool:   "update_item", args: fmt.Sprintf(`{"id":%q,"name":"Stolen coat","brand":"Hijacked"}`, bobItem.ID),
			wantError: "item not found",
		},
		{
			name: "read token cannot write",
			sub:  "alice", tool: "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, aliceItem.ID),
			wantError: "lacks the write scope",
		},
		{
			name:   "write token logs own wear",
			sub:    "alice",
			scopes: writeScope,
			tool:   "log_wear", args: fmt.Sprintf(`{"item_id":%q}`, aliceItem.ID),
			wantJSON: []string{`"wear_count":1`},
		},
		{
			name:   "write token creates own outfit",
			sub:    "bob",
			scopes: writeScope,
			tool:   "create_outfit", args: fmt.Sprintf(`{"name":"Winter walk","item_ids":[%q]}`, bobItem.ID),
			wantJSON: []string{`"name":"Winter walk"`, "Bob wool coat"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := env.provider.IssueToken(t, map[string]any{"sub": tt.sub, "scope": fmt.Sprintf("%s %s", readScope, tt.scopes)})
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
			for _, not := range tt.notJSON {
				assert.NotContains(t, string(raw), not)
			}
		})
	}

	bobCtx := identity.SetInContext(t.Context(), identity.User{UserID: bob, IsAuthenticated: true})
	stored, err := env.items.GetItem(bobCtx, bobItem.ID)
	require.NoError(t, err)
	assert.Equal(t, "Bob wool coat", stored.Name)
	assert.Empty(t, stored.Brand)
}

func TestIntegrationMCPWishlist(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	env.createUser(t, "carol")

	tests := []struct {
		name      string
		args      string
		wantError string
		wantJSON  []string
	}{
		{
			name:      "unknown category is rejected with the allowed values",
			args:      `{"kind":"style","name":"Cable jumper","category":"Knitwear"}`,
			wantError: "category must be one of: Tops, Bottoms, Shoes, Outerwear, Accessories, Dresses",
		},
		{
			name:     "known category is saved",
			args:     `{"kind":"style","name":"Cable jumper","category":"Tops"}`,
			wantJSON: []string{`"category":"Tops"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := env.provider.IssueToken(t, map[string]any{"sub": "carol", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

			result := env.callTool(t, token, "add_to_wishlist", tt.args)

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
		})
	}
}

func TestIntegrationMCPWishlistEditAndDelete(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	env.createUser(t, "dave")
	env.createUser(t, "erin")
	dave := env.provider.IssueToken(t, map[string]any{"sub": "dave", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	erin := env.provider.IssueToken(t, map[string]any{"sub": "erin", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	created := env.callTool(t, dave, "add_to_wishlist", `{"kind":"product","name":"Loafers","url":"https://shop.example.com/loafers","category":"Shoes","notes":"Tan"}`)
	require.False(t, created.IsError, textOf(created))
	var entry struct {
		ID string `json:"id"`
	}
	raw, err := json.Marshal(created.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &entry))

	updated := env.callTool(t, dave, "update_wishlist", fmt.Sprintf(`{"id":%q,"brand":"Loake","size":{"system":"uk","value":"9"}}`, entry.ID))
	require.False(t, updated.IsError, textOf(updated))
	raw, err = json.Marshal(updated.StructuredContent)
	require.NoError(t, err)
	for _, want := range []string{`"brand":"Loake"`, `"name":"Loafers"`, `"notes":"Tan"`, `"category":"Shoes"`, `"size":"UK 9"`, `"links":["https://shop.example.com/loafers"]`} {
		assert.Contains(t, string(raw), want)
	}

	foreignUpdate := env.callTool(t, erin, "update_wishlist", fmt.Sprintf(`{"id":%q,"brand":"Hijacked"}`, entry.ID))
	require.True(t, foreignUpdate.IsError)
	assert.Contains(t, textOf(foreignUpdate), "not found")

	foreignDelete := env.callTool(t, erin, "delete_wishlist", fmt.Sprintf(`{"id":%q}`, entry.ID))
	require.True(t, foreignDelete.IsError)
	assert.Contains(t, textOf(foreignDelete), "not found")

	untouched := env.callTool(t, dave, "list_wishlist", `{}`)
	require.False(t, untouched.IsError, textOf(untouched))
	raw, err = json.Marshal(untouched.StructuredContent)
	require.NoError(t, err)
	assert.Contains(t, string(raw), entry.ID)
	assert.Contains(t, string(raw), `"brand":"Loake"`)
	assert.NotContains(t, string(raw), "Hijacked")

	deleted := env.callTool(t, dave, "delete_wishlist", fmt.Sprintf(`{"id":%q}`, entry.ID))
	require.False(t, deleted.IsError, textOf(deleted))

	listed := env.callTool(t, dave, "list_wishlist", `{}`)
	require.False(t, listed.IsError, textOf(listed))
	raw, err = json.Marshal(listed.StructuredContent)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), entry.ID)
}

func TestIntegrationMCPUpdateItemKeepsUnsentFields(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	frank := env.createUser(t, "frank")
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: frank, IsAuthenticated: true})
	acquired := time.Date(2025, 3, 14, 0, 0, 0, 0, time.UTC)
	created, err := env.items.CreateItem(ctx, frank, service.CreateItemInput{
		Name: "Waxed jacket", Description: "Bedale", Category: "Outerwear", Brand: "Barbour", Color: "Olive", ColorSwatch: "Green",
		Size: service.ItemSize{
			Main: &service.Size{System: service.SizeLetter, Value: "L"}, Extra: []service.Size{{System: service.SizeUKTailored, Value: "40R"}},
			Fit: service.FitLarge, FitNote: "Room for a jumper",
		},
		ImageURL: "/images/jacket.png", Price: &service.Money{Minor: 37900, Currency: "GBP"}, Retailer: "Barbour", SourceURL: "https://shop.example.com/bedale",
		OuterwearType: "Jacket", Formality: "casual", Pattern: "check",
		Materials:      []service.Material{{Name: "Cotton", Percent: new(100), Part: "Shell"}, {Name: "Wool", Percent: new(80), Part: "Lining"}},
		WashingDetails: "Sponge clean only",
		CareInstructions: []carelabel.Instruction{
			{Kind: carelabel.DoNotWash, Text: "Do not wash"},
			{Kind: carelabel.Iron, Text: "Iron low", Heat: carelabel.Low},
		},
		AcquiredOn: &acquired, LaundryThreshold: new(12), OutdoorLayer: new(true), Seasons: []string{"autumn", "winter"},
	})
	require.NoError(t, err)
	before, err := env.items.GetItem(ctx, created.ID)
	require.NoError(t, err)
	token := env.provider.IssueToken(t, map[string]any{"sub": "frank", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	result := env.callTool(t, token, "update_item", fmt.Sprintf(`{"id":%q,"name":"Bedale jacket"}`, created.ID))

	require.False(t, result.IsError, textOf(result))
	after, err := env.items.GetItem(ctx, created.ID)
	require.NoError(t, err)
	want := before
	want.Name = "Bedale jacket"
	assert.Equal(t, want, after)
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	for _, field := range []string{`"name":"Bedale jacket"`, `"price":{"amount":"379.00","currency":"GBP"}`, `"size":"L / UK 40R"`, `"image_url":"/images/jacket.png"`} {
		assert.Contains(t, string(raw), field)
	}
	var detail struct {
		Materials []json.RawMessage `json:"materials"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail))
	require.Len(t, detail.Materials, 2)

	edited := env.callTool(t, token, "update_item", fmt.Sprintf(`{"id":%q,"materials":[%s,{"name":"Viscose","percent":100,"part":"Lining"}]}`, created.ID, detail.Materials[0]))

	require.False(t, edited.IsError, textOf(edited))
	after, err = env.items.GetItem(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, []service.Material{{Name: "Cotton", Percent: new(100), Part: "Shell"}, {Name: "Viscose", Percent: new(100), Part: "Lining"}}, after.Materials)
}

func TestIntegrationMCPCreateItem(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	env.createUser(t, "gina")
	token := env.provider.IssueToken(t, map[string]any{"sub": "gina", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	created := env.callTool(t, token, "create_item", `{"name":"Suede loafers","category":"Shoes","brand":"Loake","size":{"system":"uk","value":"9.5"},
		"price":{"amount":"180","currency":"GBP"},"materials":[{"name":"Suede","percent":100}],"acquired_on":"2026-11-02","laundry_threshold":0,"seasons":["spring"]}`)

	require.False(t, created.IsError, textOf(created))
	raw, err := json.Marshal(created.StructuredContent)
	require.NoError(t, err)
	for _, field := range []string{
		`"name":"Suede loafers"`, `"category":"Shoes"`, `"size":"UK 9.5"`, `"price":{"amount":"180.00","currency":"GBP"}`,
		`"materials":[{"name":"Suede","percent":100}]`, `"acquired_on":"2026-11-02"`, `"laundry_threshold":0`, `"seasons":["spring"]`,
	} {
		assert.Contains(t, string(raw), field)
	}

	invalid := env.callTool(t, token, "create_item", `{"name":"Suede loafers","category":"Shoes","size":{"system":"letter","value":"M"}}`)

	require.True(t, invalid.IsError)
	assert.Contains(t, textOf(invalid), "invalid input: size system not allowed for category")
}

func TestIntegrationMCPUpdateOutfit(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	hana := env.createUser(t, "hana")
	env.createUser(t, "ivan")
	shirt := env.createItem(t, hana, "Oxford shirt")
	chinos := env.createItem(t, hana, "Navy chinos")
	token := env.provider.IssueToken(t, map[string]any{"sub": "hana", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "ivan", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	created := env.callTool(t, token, "create_outfit", fmt.Sprintf(
		`{"name":"Office","description":"Monday look","item_ids":[%q,%q],"tags":["work"],"seasons":["autumn"]}`, shirt.ID, chinos.ID))
	require.False(t, created.IsError, textOf(created))
	var before struct {
		ID string `json:"id"`
	}
	raw, err := json.Marshal(created.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &before))

	result := env.callTool(t, token, "update_outfit", fmt.Sprintf(`{"id":%q,"name":"Friday office","tags":["Smart","date night"]}`, before.ID))

	require.False(t, result.IsError, textOf(result))
	fetched := env.callTool(t, token, "get_outfit", fmt.Sprintf(`{"id":%q}`, before.ID))
	require.False(t, fetched.IsError, textOf(fetched))
	var updated, got map[string]any
	raw, err = json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &updated))
	raw, err = json.Marshal(fetched.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, got, updated)
	assert.Equal(t, "Friday office", got["name"])
	assert.Equal(t, "Monday look", got["description"])
	assert.Equal(t, []any{"date night", "smart"}, got["tags"])
	assert.Equal(t, []any{"autumn"}, got["seasons"])
	items, ok := got["items"].([]any)
	require.True(t, ok)
	require.Len(t, items, 2)
	assert.Equal(t, shirt.ID.String(), items[0].(map[string]any)["id"])
	assert.Equal(t, chinos.ID.String(), items[1].(map[string]any)["id"])

	cleared := env.callTool(t, token, "update_outfit", fmt.Sprintf(`{"id":%q,"description":"","item_ids":[%q]}`, before.ID, chinos.ID))

	require.False(t, cleared.IsError, textOf(cleared))
	raw, err = json.Marshal(cleared.StructuredContent)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), `"description"`)
	assert.NotContains(t, string(raw), shirt.ID.String())
	assert.Contains(t, string(raw), `"name":"Friday office"`)

	foreign := env.callTool(t, intruder, "update_outfit", fmt.Sprintf(`{"id":%q,"name":"Hijacked"}`, before.ID))

	require.True(t, foreign.IsError)
	assert.Contains(t, textOf(foreign), "outfit not found")
}

type integrationEnv struct {
	*testEnv
	pool  *pgxpool.Pool
	items *service.ItemService
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	return newIntegrationEnvWith(t, integrationDeps{})
}

type integrationDeps struct {
	images transportmcp.ImageFetcher
	items  func(pool *pgxpool.Pool) *service.ItemService
}

func newIntegrationEnvWith(t *testing.T, deps integrationDeps) *integrationEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := service.NewItemService(service.NewItemServiceInput{Queries: db.New(pool), Transactions: store.NewItemTransactions(pool)})
	if deps.items != nil {
		items = deps.items(pool)
	}
	wearStore := store.NewWearStore(pool)
	wishlistStore := store.NewWishlistStore(pool)

	env := &integrationEnv{testEnv: &testEnv{t: t, provider: gothreadstest.NewTestOIDCProvider(t, resourceURL)}, pool: pool, items: items}

	scopes := transportmcp.Scopes{Read: readScope, Write: writeScope}
	server := transportmcp.NewServer(transportmcp.NewServerInput{
		Logger: logger, Version: "test", Scopes: scopes,
		Items:          items,
		Outfits:        service.NewOutfitService(logger, db.New(pool), items, nil, nil, nil, nil).WithEditor(store.NewOutfitEditStore(pool)),
		Calendar:       service.NewCalendarService(wearStore).WithItems(items),
		Occasions:      service.NewOccasionService(store.NewOccasionStore(pool)),
		Wear:           service.NewWearService(wearStore),
		WishlistReader: wishlistStore,
		WishlistWriter: service.NewWishlistService(service.NewWishlistServiceInput{Store: wishlistStore, Logger: logger}),
		Trips:          service.NewTripService(store.NewTripStore(pool)),
		Images:         deps.images,
		Now:            func() time.Time { return time.Now() },
	})
	oidcProvider, err := oidc.NewProvider(t.Context(), env.provider.Issuer())
	require.NoError(t, err)
	verifier := transportmcp.NewVerifier(transportmcp.NewVerifierInput{
		Logger:    logger,
		Verifier:  oidcProvider.Verifier(&oidc.Config{SkipClientIDCheck: true}),
		Users:     service.NewAuthService(store.NewUserStore(db.New(pool))),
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

func (env *integrationEnv) createUser(t *testing.T, sub string) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := env.pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, fmt.Sprintf("%s@example.com", sub), sub, sub, "test",
	)
	require.NoError(t, err)
	return id
}

func (env *integrationEnv) createItem(t *testing.T, userID uuid.UUID, name string) service.Item {
	t.Helper()

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: name, Category: "tops"})
	require.NoError(t, err)
	return item
}

func TestIntegrationMCPCopies(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	jo := env.createUser(t, "jo")
	kim := env.createUser(t, "kim")
	first := env.createItem(t, jo, "White oxford (1 of 2)")
	second := env.createItem(t, jo, "White oxford (2 of 2)")
	strangers := env.createItem(t, kim, "Kim's oxford")
	token := env.provider.IssueToken(t, map[string]any{"sub": "jo", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	created := env.callTool(t, token, "create_item", `{"name":"Navy socks","category":"Accessories","quantity":4}`)
	require.False(t, created.IsError, textOf(created))
	var socks struct {
		ID        string `json:"id"`
		CopyCount int    `json:"copy_count"`
		Copies    []struct {
			ID string `json:"id"`
		} `json:"copies"`
	}
	decodeStructured(t, created, &socks)
	assert.Equal(t, 4, socks.CopyCount)
	assert.Len(t, socks.Copies, 3)

	added := env.callTool(t, token, "add_item_copies", fmt.Sprintf(`{"item_id":%q,"count":2}`, socks.Copies[0].ID))
	require.False(t, added.IsError, textOf(added))
	decodeStructured(t, added, &socks)
	assert.Equal(t, 6, socks.CopyCount)

	tooMany := env.callTool(t, token, "add_item_copies", fmt.Sprintf(`{"item_id":%q,"count":7}`, socks.ID))
	require.True(t, tooMany.IsError)
	assert.Contains(t, textOf(tooMany), "at most 12")

	search := env.callTool(t, token, "search_items", `{"query":"socks"}`)
	require.False(t, search.IsError, textOf(search))
	var found struct {
		Items []struct {
			CopyCount int `json:"copy_count"`
		} `json:"items"`
		Total int `json:"total"`
	}
	decodeStructured(t, search, &found)
	require.Equal(t, 1, found.Total, "copies collapse to one result")
	assert.Equal(t, 6, found.Items[0].CopyCount)
	expanded := env.callTool(t, token, "search_items", `{"query":"socks","expand_copies":true}`)
	decodeStructured(t, expanded, &found)
	assert.Equal(t, 6, found.Total)

	stolen := env.callTool(t, token, "group_items_as_copies", fmt.Sprintf(`{"item_ids":[%q,%q]}`, first.ID, strangers.ID))
	require.True(t, stolen.IsError)
	assert.Contains(t, textOf(stolen), "item not found")

	grouped := env.callTool(t, token, "group_items_as_copies", fmt.Sprintf(`{"item_ids":[%q,%q],"name":"White oxford"}`, first.ID, second.ID))
	require.False(t, grouped.IsError, textOf(grouped))
	var group struct {
		CopyCount int `json:"copy_count"`
		Items     []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	decodeStructured(t, grouped, &group)
	assert.Equal(t, 2, group.CopyCount)
	for _, it := range group.Items {
		assert.Equal(t, "White oxford", it.Name)
	}
}

func decodeStructured(t *testing.T, result mcp.CallToolResult, into any) {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, into))
}
