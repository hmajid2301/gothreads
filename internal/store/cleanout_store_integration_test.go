package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationCleanoutStore_CreateResumesOpenSession(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	ctx := authContext(t.Context(), createUser(t, pool))

	_, err := cleanout.OpenCleanoutSession(ctx)
	require.ErrorIs(t, err, service.ErrNotFound)

	first, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{Category: "Tops"})
	require.NoError(t, err)
	second, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{NotWornMonths: 6})
	require.NoError(t, err)

	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, service.CleanoutScope{Category: "Tops"}, second.Scope)
	open, err := cleanout.OpenCleanoutSession(ctx)
	require.NoError(t, err)
	assert.Equal(t, first.ID, open.ID)
	assert.Equal(t, service.CleanoutScope{Category: "Tops"}, open.Scope)
	assert.Empty(t, open.Decisions)

	require.NoError(t, cleanout.DiscardCleanoutSession(ctx, first.ID))
	_, err = cleanout.OpenCleanoutSession(ctx)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, cleanout.DiscardCleanoutSession(ctx, first.ID), service.ErrNotFound)

	fresh, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, fresh.ID)
}

func TestIntegrationCleanoutStore_DecisionsUpsertAndUndo(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	shirt := insertCleanoutItem(t, ctx, pool, userID, "Oxford shirt")
	chinos := insertCleanoutItem(t, ctx, pool, userID, "Stone chinos")
	session, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)

	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: shirt, Decision: service.CleanoutKeep})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: chinos, Decision: service.CleanoutDonate})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: shirt, Decision: service.CleanoutSell})

	assert.Equal(t, []cleanoutPick{{shirt, service.CleanoutSell}, {chinos, service.CleanoutDonate}}, openPicks(t, ctx, cleanout))

	undone, err := cleanout.UndoCleanoutDecision(ctx, session.ID)
	require.NoError(t, err)
	assert.Equal(t, shirt, undone)
	assert.Equal(t, []cleanoutPick{{chinos, service.CleanoutDonate}}, openPicks(t, ctx, cleanout))

	undone, err = cleanout.UndoCleanoutDecision(ctx, session.ID)
	require.NoError(t, err)
	assert.Equal(t, chinos, undone)

	_, err = cleanout.UndoCleanoutDecision(ctx, session.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationCleanoutStore_RejectsDecisionsOutsideOpenSession(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	shirt := insertCleanoutItem(t, ctx, pool, userID, "Oxford shirt")
	archived := insertCleanoutItem(t, ctx, pool, userID, "Worn-out loafers")
	_, err := pool.Exec(ctx, `UPDATE items SET archived_at = now(), left_on = CURRENT_DATE WHERE id = $1`, archived)
	require.NoError(t, err)
	session, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)

	tests := []struct {
		name string
		in   service.CleanoutDecisionInput
	}{
		{name: "archived item", in: service.CleanoutDecisionInput{SessionID: session.ID, ItemID: archived, Decision: service.CleanoutKeep}},
		{name: "unknown item", in: service.CleanoutDecisionInput{SessionID: session.ID, ItemID: uuid.Must(uuid.NewV7()), Decision: service.CleanoutKeep}},
		{name: "unknown session", in: service.CleanoutDecisionInput{SessionID: uuid.Must(uuid.NewV7()), ItemID: shirt, Decision: service.CleanoutKeep}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorIs(t, cleanout.UpsertCleanoutDecision(ctx, tt.in), service.ErrNotFound)
		})
	}

	_, err = pool.Exec(ctx, `UPDATE cleanout_sessions SET applied_at = now() WHERE id = $1`, session.ID)
	require.NoError(t, err)
	err = cleanout.UpsertCleanoutDecision(ctx, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: shirt, Decision: service.CleanoutKeep})
	require.ErrorIs(t, err, service.ErrNotFound, "an applied session takes no more decisions")
	_, err = cleanout.OpenCleanoutSession(ctx)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationCleanoutStore_RLS(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	ownerID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), ownerID), authContext(t.Context(), strangerID)
	shirt := insertCleanoutItem(t, ctx, pool, ownerID, "Oxford shirt")
	strangerShirt := insertCleanoutItem(t, strangerCtx, pool, strangerID, "Flannel shirt")
	session, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: shirt, Decision: service.CleanoutRepair})
	strangerSession, err := cleanout.CreateCleanoutSession(strangerCtx, service.CleanoutScope{})
	require.NoError(t, err)
	require.NotEqual(t, session.ID, strangerSession.ID)

	tests := []struct {
		name string
		call func() error
	}{
		{name: "stranger decides in owner's session", call: func() error {
			return cleanout.UpsertCleanoutDecision(strangerCtx, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: strangerShirt, Decision: service.CleanoutKeep})
		}},
		{name: "stranger decides on owner's item", call: func() error {
			return cleanout.UpsertCleanoutDecision(strangerCtx, service.CleanoutDecisionInput{SessionID: strangerSession.ID, ItemID: shirt, Decision: service.CleanoutKeep})
		}},
		{name: "owner decides on stranger's item", call: func() error {
			return cleanout.UpsertCleanoutDecision(ctx, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: strangerShirt, Decision: service.CleanoutKeep})
		}},
		{name: "stranger undoes owner's decision", call: func() error {
			_, err := cleanout.UndoCleanoutDecision(strangerCtx, session.ID)
			return err
		}},
		{name: "stranger discards owner's session", call: func() error {
			return cleanout.DiscardCleanoutSession(strangerCtx, session.ID)
		}},
		{name: "anonymous opens a session", call: func() error {
			_, err := cleanout.OpenCleanoutSession(t.Context())
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorIs(t, tt.call(), service.ErrNotFound)
		})
	}

	open, err := cleanout.OpenCleanoutSession(strangerCtx)
	require.NoError(t, err)
	assert.Equal(t, strangerSession.ID, open.ID)
	assert.Empty(t, open.Decisions)
	assert.Equal(t, []cleanoutPick{{shirt, service.CleanoutRepair}}, openPicks(t, ctx, cleanout))
}

func TestIntegrationCleanoutStore_ApplyIsIdempotent(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	ownerID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), ownerID), authContext(t.Context(), strangerID)
	session, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)

	require.ErrorIs(t, cleanout.ApplyCleanoutSession(strangerCtx, session.ID), service.ErrNotFound)
	require.NoError(t, cleanout.ApplyCleanoutSession(ctx, session.ID))
	require.ErrorIs(t, cleanout.ApplyCleanoutSession(ctx, session.ID), service.ErrNotFound)

	_, err = cleanout.OpenCleanoutSession(ctx)
	require.ErrorIs(t, err, service.ErrNotFound)
	var applied int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM cleanout_sessions WHERE applied_at IS NOT NULL`).Scan(&applied))
	assert.Equal(t, 1, applied)
}

func TestIntegrationCleanoutStore_FollowUp(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	cleanout := store.NewCleanoutStore(pool)
	ownerID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), ownerID), authContext(t.Context(), strangerID)
	loafers := insertCleanoutItem(t, ctx, pool, ownerID, "Suede loafers")
	jacket := insertCleanoutItem(t, ctx, pool, ownerID, "Waxed jacket")
	boots := insertCleanoutItem(t, ctx, pool, ownerID, "Chelsea boots")
	knit := insertCleanoutItem(t, ctx, pool, ownerID, "Shetland jumper")
	tee := insertCleanoutItem(t, ctx, pool, ownerID, "Grey tee")

	_, err := cleanout.LastCleanoutFollowUp(ctx)
	require.ErrorIs(t, err, service.ErrNotFound)

	session, err := cleanout.CreateCleanoutSession(ctx, service.CleanoutScope{})
	require.NoError(t, err)
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: loafers, Decision: service.CleanoutSell})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: jacket, Decision: service.CleanoutSell})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: boots, Decision: service.CleanoutRepair})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: knit, Decision: service.CleanoutRepair})
	decide(t, ctx, cleanout, service.CleanoutDecisionInput{SessionID: session.ID, ItemID: tee, Decision: service.CleanoutDonate})
	_, err = pool.Exec(ctx, `INSERT INTO item_repairs (user_id, item_id, kind, description, done_on, created_at) VALUES ($1, $2, 'repair', 'Darned elbow', CURRENT_DATE, now() - interval '1 day')`, ownerID, knit)
	require.NoError(t, err)
	require.NoError(t, cleanout.ApplyCleanoutSession(ctx, session.ID))
	_, err = pool.Exec(ctx, `UPDATE items SET archived_at = now(), archive_destination = 'sold', archive_amount_minor = 4500, archive_currency = 'GBP', left_on = CURRENT_DATE WHERE id = $1`, loafers)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO item_repairs (user_id, item_id, kind, description, dropped_on) VALUES ($1, $2, 'shoe_repair', 'Resole', CURRENT_DATE)`, ownerID, boots)
	require.NoError(t, err)

	followUp, err := cleanout.LastCleanoutFollowUp(ctx)
	require.NoError(t, err)

	assert.Equal(t, session.ID, followUp.SessionID)
	assert.Equal(t, []followUpRow{{"Suede loafers", true, false}, {"Waxed jacket", false, false}}, followUpRows(followUp.Sell))
	assert.Equal(t, []followUpRow{{"Chelsea boots", false, true}, {"Shetland jumper", false, false}}, followUpRows(followUp.Repair))
	require.NotNil(t, followUp.Sell[0].Item.Archive.Amount)
	assert.Equal(t, service.Money{Minor: 4500, Currency: "GBP"}, *followUp.Sell[0].Item.Archive.Amount)

	_, err = cleanout.LastCleanoutFollowUp(strangerCtx)
	require.ErrorIs(t, err, service.ErrNotFound)
}

type followUpRow struct {
	Name         string
	Archived     bool
	RepairLogged bool
}

func followUpRows(items []service.CleanoutFollowUpItem) []followUpRow {
	rows := make([]followUpRow, len(items))
	for i, it := range items {
		rows[i] = followUpRow{Name: it.Item.Name, Archived: it.Item.Archived, RepairLogged: it.RepairLogged}
	}
	return rows
}

type cleanoutPick struct {
	ItemID   uuid.UUID
	Decision string
}

func insertCleanoutItem(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, name string) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO items (user_id, name, category) VALUES ($1, $2, 'Tops') RETURNING id`, userID, name).Scan(&id))
	return id
}

func decide(t *testing.T, ctx context.Context, cleanout *store.CleanoutStore, in service.CleanoutDecisionInput) {
	t.Helper()

	require.NoError(t, cleanout.UpsertCleanoutDecision(ctx, in))
}

func openPicks(t *testing.T, ctx context.Context, cleanout *store.CleanoutStore) []cleanoutPick {
	t.Helper()

	session, err := cleanout.OpenCleanoutSession(ctx)
	require.NoError(t, err)
	picks := make([]cleanoutPick, len(session.Decisions))
	for i, d := range session.Decisions {
		picks[i] = cleanoutPick{ItemID: d.ItemID, Decision: d.Decision}
	}
	return picks
}
