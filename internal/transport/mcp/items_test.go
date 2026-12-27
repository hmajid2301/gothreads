package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
)

func TestUnitMCPUpdateItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	current := fullItem(itemID)
	unchanged := service.UpdateItemInput{
		Name: "Oxford shirt", Description: "Button-down", Category: "Tops", Brand: "Drake's", Color: "Sky blue", ColorSwatch: "Light blue",
		Size: current.Size, Price: current.Price, Retailer: "Drake's London", SourceURL: "https://shop.example.com/oxford",
		Formality: "smart_casual", Pattern: "none", Materials: current.Materials, WashingDetails: "Wash at 30",
		AcquiredOn: current.AcquiredOn, LaundryThreshold: current.LaundryThreshold, OutdoorLayer: current.OutdoorLayer, Seasons: current.Seasons,
	}

	tests := []struct {
		name      string
		scopes    string
		args      string
		current   service.Item
		want      func(in *service.UpdateItemInput)
		updateErr error
		wantError string
		wantJSON  []string
	}{
		{
			name: "update needs write", args: fmt.Sprintf(`{"id":%q,"name":"Shirt"}`, itemID),
			wantError: "lacks the write scope",
		},
		{
			name: "only the name changes", scopes: writeScope, current: current,
			args: fmt.Sprintf(`{"id":%q,"name":"Blue Oxford shirt"}`, itemID),
			want: func(in *service.UpdateItemInput) { in.Name = "Blue Oxford shirt" },
			wantJSON: []string{
				`"name":"Oxford shirt"`, `"price":{"amount":"95.00","currency":"GBP"}`, `"retailer":"Drake's London"`, `"acquired_on":"2025-03-14"`,
				`"laundry_threshold":3`, `"outdoor_layer":false`, `"materials":[{"name":"Cotton","part":"Shell","percent":100},{"name":"Wool","part":"Lining","percent":80}]`,
			},
		},
		{
			name: "every field is overlaid and normalised", scopes: writeScope, current: current,
			args: fmt.Sprintf(`{"id":%q,"description":"","category":"outerwear","brand":"Barbour","color":"Olive","color_swatch":"green",
				"size":{"system":"letter","value":"m"},"price":{"amount":"250","currency":"eur"},"retailer":"","source_url":"",
				"outerwear_type":"jacket","formality":"Casual","pattern":"check","materials":[{"name":"Waxed cotton","percent":100}],
				"washing_details":"Sponge clean","acquired_on":"2026-12-01","laundry_threshold":-1,"outdoor_layer":"yes","seasons":["autumn","WINTER"]}`, itemID),
			want: func(in *service.UpdateItemInput) {
				in.Description, in.Category, in.Brand, in.Color, in.ColorSwatch = "", "Outerwear", "Barbour", "Olive", "Green"
				in.Size = service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "m"}, Fit: service.FitTrue, FitNote: "Roomy"}
				in.Price = &service.Money{Minor: 25000, Currency: "EUR"}
				in.Retailer, in.SourceURL, in.OuterwearType, in.Formality, in.Pattern = "", "", "Jacket", "casual", "check"
				in.Materials = []service.Material{{Name: "Waxed cotton", Percent: new(100)}}
				in.WashingDetails = "Sponge clean"
				in.AcquiredOn = new(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
				in.LaundryThreshold, in.OutdoorLayer = nil, new(true)
				in.Seasons = []string{"autumn", "winter"}
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "materials echoed back from the output keep their parts", scopes: writeScope, current: current,
			args: fmt.Sprintf(`{"id":%q,"materials":[{"name":"Cotton","percent":100,"part":"Shell"},{"name":"Viscose","percent":100,"part":"Lining"}]}`, itemID),
			want: func(in *service.UpdateItemInput) {
				in.Materials = []service.Material{{Name: "Cotton", Percent: new(100), Part: "Shell"}, {Name: "Viscose", Percent: new(100), Part: "Lining"}}
			},
			wantJSON: []string{`"part":"Shell"`, `"part":"Lining"`},
		},
		{
			name: "empty values clear size, price, materials, seasons and acquired date", scopes: writeScope, current: current,
			args: fmt.Sprintf(`{"id":%q,"size":{},"price":{},"materials":[],"seasons":[],"acquired_on":"","outdoor_layer":"","formality":""}`, itemID),
			want: func(in *service.UpdateItemInput) {
				in.Size, in.Price, in.Materials, in.Seasons, in.AcquiredOn, in.OutdoorLayer, in.Formality = service.ItemSize{}, nil, []service.Material{}, []string{}, nil, nil, ""
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "a new price amount keeps the stored currency", scopes: writeScope, current: current,
			args:     fmt.Sprintf(`{"id":%q,"price":{"amount":"80.5"}}`, itemID),
			want:     func(in *service.UpdateItemInput) { in.Price = &service.Money{Minor: 8050, Currency: "GBP"} },
			wantJSON: []string{`"id"`},
		},
		{
			name: "a price needs a currency when the item has none", scopes: writeScope, current: service.Item{ID: itemID, Name: "Tee", Category: "Tops"},
			args:      fmt.Sprintf(`{"id":%q,"price":{"amount":"20"}}`, itemID),
			wantError: "currency is required",
		},
		{
			name: "an uncategorised draft needs a category", scopes: writeScope, current: service.Item{ID: itemID, Name: "Imported", IsDraft: true},
			args:      fmt.Sprintf(`{"id":%q,"name":"Linen shirt"}`, itemID),
			wantError: "set a category to publish this draft",
		},
		{
			name: "nothing to change", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q}`, itemID),
			wantError: "send at least one field to change",
		},
		{
			name: "empty name", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"name":"  "}`, itemID),
			wantError: "name can't be empty",
		},
		{
			name: "category can't be cleared", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"category":""}`, itemID),
			wantError: "category must be one of",
		},
		{
			name: "unknown pattern", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"pattern":"tartan"}`, itemID),
			wantError: "pattern must be one of",
		},
		{
			name: "unknown accessory type", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"accessory_type":"Cufflinks"}`, itemID),
			wantError: "accessory_type must be one of",
		},
		{
			name: "accessory type on a top", scopes: writeScope, current: current,
			args:      fmt.Sprintf(`{"id":%q,"accessory_type":"Belt"}`, itemID),
			wantError: "accessory_type only applies to Accessories",
		},
		{
			name: "bad laundry threshold", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"laundry_threshold":31}`, itemID),
			wantError: "laundry_threshold must be -1",
		},
		{
			name: "bad outdoor layer", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"outdoor_layer":"maybe"}`, itemID),
			wantError: "outdoor_layer must be yes, no or empty",
		},
		{
			name: "future acquired date", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"acquired_on":"2026-12-25"}`, itemID),
			wantError: "acquired_on can't be in the future",
		},
		{
			name: "bad source url", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"source_url":"javascript:alert(1)"}`, itemID),
			wantError: "source_url must be an http or https link",
		},
		{
			name: "long brand", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"brand":%q}`, itemID, strings.Repeat("b", 101)),
			wantError: "brand must be at most 100 characters",
		},
		{
			name: "unknown season", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"seasons":["monsoon"]}`, itemID),
			wantError: "season must be spring, summer, autumn or winter",
		},
		{
			name: "material errors pass through", scopes: writeScope, current: current,
			args: fmt.Sprintf(`{"id":%q,"materials":[{"name":"Wool","percent":120}]}`, itemID),
			want: func(in *service.UpdateItemInput) {
				in.Materials = []service.Material{{Name: "Wool", Percent: new(120)}}
			},
			updateErr: fmt.Errorf("failed to normalise: %w", service.ErrMaterialPercentInvalid),
			wantError: "invalid input: failed to normalise: material percent out of range",
		},
		{
			name: "acquired after the item left", scopes: writeScope, current: current,
			args:      fmt.Sprintf(`{"id":%q,"acquired_on":"2026-12-10"}`, itemID),
			want:      func(in *service.UpdateItemInput) { in.AcquiredOn = new(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)) },
			updateErr: service.ErrAcquiredAfterLeftOn,
			wantError: "invalid input: acquired date is after the item left",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.current.ID != uuid.Nil {
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(tt.current, nil).Once()
			}
			if tt.want != nil {
				expected := unchanged
				tt.want(&expected)
				env.items.EXPECT().UpdateItem(mock.Anything, itemID, expected).Return(tt.current, tt.updateErr)
				if tt.updateErr == nil {
					env.items.EXPECT().GetItem(mock.Anything, itemID).Return(tt.current, nil).Once()
				}
			}
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil).Maybe()
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})

			result := env.callTool(t, token, "update_item", tt.args)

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

func TestUnitMCPCreateItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		scopes    string
		args      string
		want      *service.CreateItemInput
		createErr error
		wantError string
		wantJSON  []string
	}{
		{
			name: "create needs write", args: `{"name":"Tee","category":"Tops"}`,
			wantError: "lacks the write scope",
		},
		{
			name: "create with the minimum", scopes: writeScope,
			args:     `{"name":" Grey tee ","category":"tops"}`,
			want:     &service.CreateItemInput{Name: "Grey tee", Category: "Tops"},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, itemID)},
		},
		{
			name: "create with every field", scopes: writeScope,
			args: `{"name":"Silk tie","category":"Accessories","description":"Navy grenadine","brand":"Drake's","color":"Navy","color_swatch":"navy",
				"size":{"system":"one_size","value":"One size"},"price":{"amount":"85","currency":"gbp"},"retailer":"Drake's","source_url":"https://shop.example.com/tie",
				"accessory_type":"tie","formality":"smart","pattern":"none","materials":[{"name":"Silk","percent":100,"part":"Shell"}],"washing_details":"Dry clean",
				"acquired_on":"2026-11-02","laundry_threshold":0,"outdoor_layer":"no","seasons":["autumn"]}`,
			want: &service.CreateItemInput{
				Name: "Silk tie", Category: "Accessories", Description: "Navy grenadine", Brand: "Drake's", Color: "Navy", ColorSwatch: "Navy",
				Size:  service.ItemSize{Main: &service.Size{System: service.SizeOneSize, Value: "One size"}},
				Price: &service.Money{Minor: 8500, Currency: "GBP"}, Retailer: "Drake's", SourceURL: "https://shop.example.com/tie",
				AccessoryType: "Tie", Formality: "smart", Pattern: "none", Materials: []service.Material{{Name: "Silk", Percent: new(100), Part: "Shell"}},
				WashingDetails: "Dry clean", AcquiredOn: new(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)), LaundryThreshold: new(0), OutdoorLayer: new(false),
				Seasons: []string{"autumn"},
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, itemID)},
		},
		{
			name: "create needs a name", scopes: writeScope,
			args:      `{"category":"Tops"}`,
			wantError: "name can't be empty",
		},
		{
			name: "create needs a category", scopes: writeScope,
			args:      `{"name":"Tee"}`,
			wantError: "category must be one of",
		},
		{
			name: "create needs a currency with a price", scopes: writeScope,
			args:      `{"name":"Tee","category":"Tops","price":{"amount":"20"}}`,
			wantError: "currency is required",
		},
		{
			name: "create rejects a bad currency", scopes: writeScope,
			args:      `{"name":"Tee","category":"Tops","price":{"amount":"20","currency":"pounds"}}`,
			wantError: "currency must be a 3-letter ISO 4217 code",
		},
		{
			name: "create rejects a bad amount", scopes: writeScope,
			args:      `{"name":"Tee","category":"Tops","price":{"amount":"-3","currency":"GBP"}}`,
			wantError: "amount must be 0 or more, like 79.99",
		},
		{
			name: "create rejects an outerwear type on shoes", scopes: writeScope,
			args:      `{"name":"Boots","category":"Shoes","outerwear_type":"Coat"}`,
			wantError: "outerwear_type only applies to Outerwear",
		},
		{
			name: "create passes size errors through", scopes: writeScope,
			args:      `{"name":"Boots","category":"Shoes","size":{"system":"letter","value":"M"}}`,
			want:      &service.CreateItemInput{Name: "Boots", Category: "Shoes", Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}}},
			createErr: service.SizeSystemError{System: service.SizeLetter, Category: "Shoes"},
			wantError: "invalid input: size system not allowed for category",
		},
		{
			name: "create hides internal errors", scopes: writeScope,
			args:      `{"name":"Tee","category":"Tops"}`,
			want:      &service.CreateItemInput{Name: "Tee", Category: "Tops"},
			createErr: assert.AnError,
			wantError: "failed to run create_item",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.want != nil {
				created := service.Item{ID: itemID, Name: tt.want.Name, Category: tt.want.Category}
				env.items.EXPECT().CreateItem(mock.Anything, userID, *tt.want).Return(created, tt.createErr)
				env.items.EXPECT().GetItem(mock.Anything, itemID).Return(created, nil).Maybe()
			}
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil).Maybe()
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})

			result := env.callTool(t, token, "create_item", tt.args)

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

func TestUnitMCPGetItemPhotos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		cover    string
		photos   []service.ItemPhoto
		wantJSON string
		wantNot  string
	}{
		{
			name:     "cover first, then the other photos with their ids",
			cover:    "/images/cover.png",
			photos:   []service.ItemPhoto{{ID: photoID, ImageURL: "/images/back.png"}},
			wantJSON: fmt.Sprintf(`"photos":[{"cover":true,"url":"/images/cover.png"},{"id":%q,"url":"/images/back.png"}]`, photoID),
		},
		{
			name:    "an item without photos lists none",
			wantNot: `"photos"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			env.items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Navy Oxford shirt", Category: "Tops", ImageURL: tt.cover, Photos: tt.photos}, nil)
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil).Maybe()
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})

			result := env.callTool(t, token, "get_item", fmt.Sprintf(`{"id":%q}`, itemID))

			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			if tt.wantJSON != "" {
				assert.Contains(t, string(raw), tt.wantJSON)
			}
			if tt.wantNot != "" {
				assert.NotContains(t, string(raw), tt.wantNot)
			}
		})
	}
}

func fullItem(id uuid.UUID) service.Item {
	acquired := time.Date(2025, 3, 14, 0, 0, 0, 0, time.UTC)
	return service.Item{
		ID: id, Name: "Oxford shirt", Description: "Button-down", Category: "Tops", Brand: "Drake's", Color: "Sky blue", ColorSwatch: "Light blue",
		Size: service.ItemSize{
			Main: &service.Size{System: service.SizeLetter, Value: "L"}, Extra: []service.Size{{System: service.SizeChest, Value: "42"}},
			Fit: service.FitTrue, FitNote: "Roomy",
		},
		ImageURL: "/images/oxford.png", Price: &service.Money{Minor: 9500, Currency: "GBP"}, Retailer: "Drake's London", SourceURL: "https://shop.example.com/oxford",
		Formality: "smart_casual", Pattern: "none", WashingDetails: "Wash at 30",
		Materials:        []service.Material{{Name: "Cotton", Percent: new(100), Part: "Shell"}, {Name: "Wool", Percent: new(80), Part: "Lining"}},
		CareInstructions: []carelabel.Instruction{{Kind: carelabel.MachineWash, Text: "Machine wash 30", MaxTempC: new(30)}},
		AcquiredOn:       &acquired, LaundryThreshold: new(3), OutdoorLayer: new(false), Seasons: []string{"spring", "summer"},
	}
}
