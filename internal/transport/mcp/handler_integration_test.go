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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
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

type integrationEnv struct {
	*testEnv
	pool  *pgxpool.Pool
	items *service.ItemService
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := gothreadstest.NewItemService(pool)
	wearStore := store.NewWearStore(pool)
	wishlistStore := store.NewWishlistStore(pool)

	env := &integrationEnv{testEnv: &testEnv{t: t, provider: gothreadstest.NewTestOIDCProvider(t, resourceURL)}, pool: pool, items: items}

	scopes := transportmcp.Scopes{Read: readScope, Write: writeScope}
	server := transportmcp.NewServer(transportmcp.NewServerInput{
		Logger: logger, Version: "test", Scopes: scopes,
		Items:          items,
		Outfits:        service.NewOutfitService(logger, db.New(pool), items, nil, nil, nil, nil),
		Calendar:       service.NewCalendarService(wearStore),
		Wear:           service.NewWearService(wearStore),
		WishlistReader: wishlistStore,
		WishlistWriter: service.NewWishlistService(service.NewWishlistServiceInput{Store: wishlistStore, Logger: logger}),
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
