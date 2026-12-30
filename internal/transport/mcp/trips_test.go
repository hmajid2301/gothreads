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
)

func TestUnitMCPTrips(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	tripID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	shirtID := uuid.Must(uuid.NewV7())
	shoesID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	depart := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	ret := time.Date(2027, 1, 13, 0, 0, 0, 0, time.UTC)
	settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: ret, Bag: service.TripBagCarryOn}
	lisbon := service.Trip{
		ID: tripID, Settings: settings, PlanVersion: 3,
		Days: []service.TripDay{
			{Date: depart, Title: "Office", OutfitID: outfitID, Status: service.OutfitDayPlanned, ItemIDs: []uuid.UUID{shirtID}},
			{Date: depart.AddDate(0, 0, 1), Title: "Proposed look", Proposed: true, ItemIDs: []uuid.UUID{shirtID}},
		},
		Pieces: []service.TripPiece{
			{Item: service.Item{ID: shirtID, Name: "Oxford shirt", Category: "Tops"}},
			{Item: service.Item{ID: shoesID, Name: "Brown loafers", Category: "Shoes"}, Extra: true, Packed: true},
		},
	}
	edit := service.TripPlanEdit{Owner: userID, TripID: tripID, ExpectedVersion: 3}
	tripArgs := fmt.Sprintf(`{"trip_id":%q}`, tripID)
	dayArgs := func(date string) string {
		return fmt.Sprintf(`{"trip_id":%q,"date":%q,"outfit_id":%q}`, tripID, date, outfitID)
	}
	getTrip := func(env *testEnv) {
		env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(lisbon, nil)
	}
	packingArgs := func(flags string, ids ...uuid.UUID) string {
		quoted := make([]string, len(ids))
		for i, id := range ids {
			quoted[i] = fmt.Sprintf("%q", id)
		}
		return fmt.Sprintf(`{"trip_id":%q,"item_ids":[%s]%s}`, tripID, strings.Join(quoted, ","), flags)
	}
	tooMany := make([]uuid.UUID, service.MaxBulkItems+1)
	for i := range tooMany {
		tooMany[i] = shirtID
	}
	wornShirt := lisbon
	wornShirt.Pieces = []service.TripPiece{{Item: service.Item{ID: shirtID, Name: "Oxford shirt", Category: "Tops"}, Worn: true}, lisbon.Pieces[1]}
	strangerID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		scopes    string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "list trips", tool: "list_trips", args: `{}`,
			setup: func(env *testEnv) {
				env.trips.EXPECT().List(mock.Anything, userID).Return([]service.Trip{lisbon}, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`, `"depart":"2027-01-10"`, `"day_count":4`, `"planned_days":2`, `"shoe_cap":2`},
		},
		{
			name: "get trip with days and packing", tool: "get_trip", args: tripArgs, setup: getTrip,
			wantJSON: []string{
				fmt.Sprintf(`"outfit_id":%q`, outfitID), `"status":"planned"`, `"status":"proposed"`, `"name":"Oxford shirt"`,
				`"uses":2`, `"days":["2027-01-10","2027-01-11"]`, `"extra":true`, `"to_pack":1`, `"packed":1`,
			},
		},
		{
			name: "get missing trip", tool: "get_trip", args: tripArgs,
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(service.Trip{}, service.ErrNotFound)
			},
			wantError: "not found",
		},
		{name: "get with a bad id", tool: "get_trip", args: `{"trip_id":"nope"}`, wantError: "not a valid id"},
		{name: "create needs write", tool: "create_trip", args: `{"destination":"Lisbon","depart":"2027-01-10","return":"2027-01-13"}`, wantError: "lacks the write scope"},
		{
			name: "create defaults to a carry-on", scopes: writeScope, tool: "create_trip", args: `{"destination":" Lisbon ","depart":"2027-01-10","return":"2027-01-13"}`,
			setup: func(env *testEnv) {
				env.trips.EXPECT().Create(mock.Anything, userID, settings).Return(lisbon, nil)
			},
			wantJSON: []string{fmt.Sprintf(`"id":%q`, tripID), `"bag":"carry_on"`},
		},
		{name: "create needs a destination", scopes: writeScope, tool: "create_trip", args: `{"destination":" ","depart":"2027-01-10","return":"2027-01-13"}`, wantError: "destination can't be empty"},
		{name: "create with a bad date", scopes: writeScope, tool: "create_trip", args: `{"destination":"Lisbon","depart":"10/01/2027","return":"2027-01-13"}`, wantError: "not a YYYY-MM-DD date"},
		{name: "create returning before departing", scopes: writeScope, tool: "create_trip", args: `{"destination":"Lisbon","depart":"2027-01-10","return":"2027-01-09"}`, wantError: "return can't be before depart"},
		{name: "create longer than two weeks", scopes: writeScope, tool: "create_trip", args: `{"destination":"Lisbon","depart":"2027-01-10","return":"2027-01-24"}`, wantError: "at most 14 days"},
		{name: "create with a bad bag", scopes: writeScope, tool: "create_trip", args: `{"destination":"Lisbon","depart":"2027-01-10","return":"2027-01-13","bag":"trunk"}`, wantError: "bag must be one of"},
		{
			name: "create overlapping another trip", scopes: writeScope, tool: "create_trip", args: `{"destination":"Lisbon","depart":"2027-01-10","return":"2027-01-13"}`,
			setup: func(env *testEnv) {
				env.trips.EXPECT().Create(mock.Anything, userID, settings).Return(service.Trip{}, service.TripOverlapError{Destination: "Porto"})
			},
			wantError: "trip overlaps another trip: Porto",
		},
		{name: "update needs write", tool: "update_trip", args: fmt.Sprintf(`{"trip_id":%q,"bag":"checked"}`, tripID), wantError: "lacks the write scope"},
		{name: "update needs a field", scopes: writeScope, tool: "update_trip", args: tripArgs, wantError: "send at least one field"},
		{
			name: "update changes only the sent fields", scopes: writeScope, tool: "update_trip",
			args: fmt.Sprintf(`{"trip_id":%q,"return":"2027-01-15","bag":"checked","shoe_cap":3,"drop_looks":true}`, tripID),
			setup: func(env *testEnv) {
				getTrip(env)
				three := 3
				want := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: ret.AddDate(0, 0, 2), Bag: service.TripBagChecked, ShoeCap: &three}
				env.trips.EXPECT().UpdateSettings(mock.Anything, userID, tripID, int64(3), want, true).Return(lisbon, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{
			name: "update that would drop looks", scopes: writeScope, tool: "update_trip", args: fmt.Sprintf(`{"trip_id":%q,"depart":"2027-01-11"}`, tripID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().UpdateSettings(mock.Anything, userID, tripID, int64(3), mock.Anything, false).Return(service.Trip{}, service.ErrTripWouldDropLooks)
			},
			wantError: "would drop saved looks",
		},
		{
			name: "update a missing trip", scopes: writeScope, tool: "update_trip", args: fmt.Sprintf(`{"trip_id":%q,"bag":"checked"}`, tripID),
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(service.Trip{}, service.ErrNotFound)
			},
			wantError: "not found",
		},
		{
			name: "update with an empty destination", scopes: writeScope, tool: "update_trip", args: fmt.Sprintf(`{"trip_id":%q,"destination":""}`, tripID), setup: getTrip,
			wantError: "destination can't be empty",
		},
		{
			name: "delete trip", scopes: writeScope, tool: "delete_trip", args: tripArgs,
			setup: func(env *testEnv) {
				env.trips.EXPECT().Delete(mock.Anything, userID, tripID).Return(nil)
			},
			wantJSON: []string{`"ok":true`},
		},
		{
			name: "delete a missing trip", scopes: writeScope, tool: "delete_trip", args: tripArgs,
			setup: func(env *testEnv) {
				env.trips.EXPECT().Delete(mock.Anything, userID, tripID).Return(service.ErrNotFound)
			},
			wantError: "not found",
		},
		{name: "delete needs write", tool: "delete_trip", args: tripArgs, wantError: "lacks the write scope"},
		{
			name: "set a trip day", scopes: writeScope, tool: "set_trip_day", args: dayArgs("2027-01-12"),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetLookFromOutfit(mock.Anything, service.SetTripOutfitInput{
					TripPlanEdit: edit, Day: depart.AddDate(0, 0, 2), Today: today, OutfitID: outfitID,
				}).Return(lisbon, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{name: "set day needs write", tool: "set_trip_day", args: dayArgs("2027-01-12"), wantError: "lacks the write scope"},
		{name: "set day with a bad outfit id", scopes: writeScope, tool: "set_trip_day", args: fmt.Sprintf(`{"trip_id":%q,"date":"2027-01-12","outfit_id":"nope"}`, tripID), wantError: "not a valid id"},
		{name: "set day outside the trip", scopes: writeScope, tool: "set_trip_day", args: dayArgs("2027-01-14"), setup: getTrip, wantError: "date must be between 2027-01-10 and 2027-01-13"},
		{
			name: "set day with a missing outfit", scopes: writeScope, tool: "set_trip_day", args: dayArgs("2027-01-12"),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetLookFromOutfit(mock.Anything, mock.Anything).Return(service.Trip{}, service.ErrNotFound)
			},
			wantError: "not found",
		},
		{
			name: "set day with an empty outfit", scopes: writeScope, tool: "set_trip_day", args: dayArgs("2027-01-12"),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetLookFromOutfit(mock.Anything, mock.Anything).Return(service.Trip{}, service.ErrEmptyTripOutfit)
			},
			wantError: "saved outfit has no pieces",
		},
		{
			name: "clear a trip day", scopes: writeScope, tool: "clear_trip_day", args: fmt.Sprintf(`{"trip_id":%q,"date":"2027-01-10"}`, tripID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().ClearTripDay(mock.Anything, service.ClearTripDayInput{TripPlanEdit: edit, Day: depart}).Return(lisbon, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{name: "clear day needs write", tool: "clear_trip_day", args: fmt.Sprintf(`{"trip_id":%q,"date":"2027-01-10"}`, tripID), wantError: "lacks the write scope"},
		{name: "clear day with a bad date", scopes: writeScope, tool: "clear_trip_day", args: fmt.Sprintf(`{"trip_id":%q,"date":"tomorrow"}`, tripID), wantError: "not a YYYY-MM-DD date"},
		{
			name: "clear day on a missing trip", scopes: writeScope, tool: "clear_trip_day", args: fmt.Sprintf(`{"trip_id":%q,"date":"2027-01-10"}`, tripID),
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(service.Trip{}, service.ErrNotFound)
			},
			wantError: "not found",
		},
		{
			name: "add extras", scopes: writeScope, tool: "add_trip_extras", args: fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q],"packed":true}`, tripID, shoesID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().AddTripExtras(mock.Anything, service.AddTripExtrasInput{TripPlanEdit: edit, ItemIDs: []uuid.UUID{shoesID}, Packed: true}).Return(lisbon, nil)
			},
			wantJSON: []string{`"name":"Brown loafers"`, `"extra":true`},
		},
		{name: "add extras needs items", scopes: writeScope, tool: "add_trip_extras", args: fmt.Sprintf(`{"trip_id":%q,"item_ids":[]}`, tripID), wantError: "item_ids needs"},
		{name: "add extras needs write", tool: "add_trip_extras", args: fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q]}`, tripID, shoesID), wantError: "lacks the write scope"},
		{
			name: "add a missing item as an extra", scopes: writeScope, tool: "add_trip_extras", args: fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q]}`, tripID, shoesID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().AddTripExtras(mock.Anything, mock.Anything).Return(service.Trip{}, service.ErrNotFound)
			},
			wantError: "not found",
		},
		{
			name: "remove an extra", scopes: writeScope, tool: "remove_trip_extra", args: fmt.Sprintf(`{"trip_id":%q,"item_id":%q}`, tripID, shoesID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetExtra(mock.Anything, userID, tripID, int64(3), shoesID, false).Return(lisbon, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{name: "remove extra needs write", tool: "remove_trip_extra", args: fmt.Sprintf(`{"trip_id":%q,"item_id":%q}`, tripID, shoesID), wantError: "lacks the write scope"},
		{
			name: "mark pieces worn", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":true`, shirtID, shoesID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetPacking(mock.Anything, userID, tripID, shirtID, true, false).Return(lisbon, nil)
				env.trips.EXPECT().SetPacking(mock.Anything, userID, tripID, shoesID, true, false).Return(wornShirt, nil)
			},
			wantJSON: []string{`"worn":true`, `"to_pack":0`},
		},
		{
			name: "mark pieces packed", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"packed":true`, shirtID, shirtID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetPacked(mock.Anything, service.SetTripPackedInput{Owner: userID, TripID: tripID, ItemID: shirtID, Packed: true}).Return(lisbon, nil).Once()
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{
			name: "move a worn piece into the bag", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":false,"packed":true`, shirtID),
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(wornShirt, nil)
				env.trips.EXPECT().SetPacking(mock.Anything, userID, tripID, shirtID, false, true).Return(lisbon, nil)
			},
			wantJSON: []string{`"destination":"Lisbon"`},
		},
		{
			name: "unpacking a worn piece changes nothing", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"packed":false`, shirtID),
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(wornShirt, nil)
			},
			wantJSON: []string{`"worn":1`},
		},
		{
			name: "packing a worn piece", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"packed":true`, shirtID),
			setup: func(env *testEnv) {
				env.trips.EXPECT().Get(mock.Anything, userID, tripID).Return(wornShirt, nil)
			},
			wantError: "is worn while travelling; send worn false to pack it",
		},
		{name: "packing needs a flag", scopes: writeScope, tool: "set_trip_packing", args: packingArgs("", shirtID), wantError: "send worn, packed or both"},
		{name: "packing a piece worn on the journey", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":true,"packed":true`, shirtID), wantError: "a worn piece isn't packed"},
		{name: "packing needs items", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":true`), wantError: "item_ids needs 1 to"},
		{name: "packing too many items", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":true`, tooMany...), wantError: "item_ids needs 1 to"},
		{name: "packing needs write", tool: "set_trip_packing", args: packingArgs(`,"worn":true`, shirtID), wantError: "lacks the write scope"},
		{
			name: "packing an item not on the list", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"worn":true`, shirtID, strangerID), setup: getTrip,
			wantError: fmt.Sprintf("item %s isn't on the trip's packing list", strangerID),
		},
		{
			name: "packing on a changed trip", scopes: writeScope, tool: "set_trip_packing", args: packingArgs(`,"packed":true`, shirtID),
			setup: func(env *testEnv) {
				getTrip(env)
				env.trips.EXPECT().SetPacked(mock.Anything, mock.Anything).Return(service.Trip{}, service.ErrTripConflict)
			},
			wantError: "trip plan has changed",
		},
		{name: "remove extra with a bad item id", scopes: writeScope, tool: "remove_trip_extra", args: fmt.Sprintf(`{"trip_id":%q,"item_id":"nope"}`, tripID), wantError: "not a valid id"},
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
		})
	}
}
