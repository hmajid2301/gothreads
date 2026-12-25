package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/service"
)

type repair struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Cost        string `json:"cost,omitempty"`
	Currency    string `json:"currency,omitempty"`
	DoneBy      string `json:"done_by,omitempty"`
	DroppedOn   string `json:"dropped_on,omitempty"`
	DueOn       string `json:"due_on,omitempty"`
	DoneOn      string `json:"done_on,omitempty"`
	Open        bool   `json:"open"`
	Overdue     bool   `json:"overdue"`
	Photos      int    `json:"photos"`
}

type openRepair struct {
	repair
	ItemID   string `json:"item_id"`
	ItemName string `json:"item_name"`
}

type affectedDay struct {
	Date  string `json:"date,omitempty"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type logRepairInput struct {
	ItemID      string `json:"item_id" jsonschema:"UUID"`
	Mode        string `json:"mode" jsonschema:"away if the item is at the repairer now, done if the work is already finished"`
	Kind        string `json:"kind" jsonschema:"alteration, repair, shoe_repair, cleaning, care or other"`
	Description string `json:"description" jsonschema:"1 to 200 chars"`
	Cost        string `json:"cost,omitempty" jsonschema:"decimal like 25.00"`
	Currency    string `json:"currency,omitempty" jsonschema:"ISO 4217; defaults to the item's price currency"`
	DoneBy      string `json:"done_by,omitempty" jsonschema:"who did it, ≤100 chars"`
	DroppedOn   string `json:"dropped_on,omitempty" jsonschema:"YYYY-MM-DD; defaults to today when mode is away"`
	DueOn       string `json:"due_on,omitempty" jsonschema:"YYYY-MM-DD expected back; only for mode away"`
	DoneOn      string `json:"done_on,omitempty" jsonschema:"YYYY-MM-DD; defaults to today when mode is done"`
}

type logRepairOutput struct {
	Repair       repair        `json:"repair"`
	AffectedDays []affectedDay `json:"affected_days,omitempty"`
}

type completeRepairInput struct {
	ID       string  `json:"id" jsonschema:"repair UUID"`
	DoneOn   string  `json:"done_on,omitempty" jsonschema:"YYYY-MM-DD; defaults to today"`
	Cost     string  `json:"cost,omitempty" jsonschema:"decimal like 25.00; replaces the stored cost"`
	Currency string  `json:"currency,omitempty" jsonschema:"ISO 4217; defaults to the stored cost currency, then the item's price currency"`
	DoneBy   *string `json:"done_by,omitempty" jsonschema:"replaces who did it"`
}

type repairOutput struct {
	Repair repair `json:"repair"`
}

type openRepairsOutput struct {
	Repairs []openRepair `json:"repairs"`
}

func (t *tools) registerRepairs(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.repairs == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_open_repairs", Annotations: readOnly,
		Description: "List repairs, alterations and care jobs that are still away (not collected), with the item and whether they are overdue. Archived items are left out.",
	}, t.listOpenRepairs)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "log_repair", Annotations: write("Log repair", false),
		Description: "Log a repair, alteration or care job on an item. Mode away marks the item at repair (suggestions skip it until it is due back) " +
			"and returns the planned days that include it; mode done records finished work. Requires write access.",
	}, t.logRepair)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "complete_repair", Annotations: write("Complete repair", false),
		Description: "Mark an open repair as collected, optionally recording the final cost and who did it. Requires write access.",
	}, t.completeRepair)
}

func (t *tools) listOpenRepairs(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, openRepairsOutput, error) {
	open := true
	repairs, err := t.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
	if err != nil {
		return nil, openRepairsOutput{}, t.toolError(ctx, "list_open_repairs", err)
	}
	today := t.today(ctx)
	out := openRepairsOutput{Repairs: make([]openRepair, len(repairs))}
	for i, r := range repairs {
		out.Repairs[i] = openRepair{repair: toRepair(r, today), ItemID: r.ItemID.String(), ItemName: r.ItemName}
	}
	return nil, out, nil
}

func (t *tools) logRepair(ctx context.Context, _ *mcp.CallToolRequest, in logRepairInput) (*mcp.CallToolResult, logRepairOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, logRepairOutput{}, err
	}
	itemID, err := parseID(in.ItemID)
	if err != nil {
		return nil, logRepairOutput{}, err
	}
	if in.Mode != service.RepairModeAway && in.Mode != service.RepairModeDone {
		return nil, logRepairOutput{}, fmt.Errorf("%w: mode must be away or done", errInvalidInput)
	}
	if service.RepairKindLabel(in.Kind) == "" {
		return nil, logRepairOutput{}, fmt.Errorf("%w: kind must be one of: %s", errInvalidInput, archiveValues(service.RepairKinds))
	}
	dates, err := parseOptionalDates(in.DroppedOn, in.DueOn, in.DoneOn)
	if err != nil {
		return nil, logRepairOutput{}, err
	}
	var cost *service.Money
	if in.Cost != "" {
		currency := in.Currency
		if currency == "" {
			it, err := t.items.GetItem(ctx, itemID)
			if err != nil {
				return nil, logRepairOutput{}, t.toolError(ctx, "log_repair", err)
			}
			if it.Price == nil {
				return nil, logRepairOutput{}, fmt.Errorf("%w: currency is required because the item has no price", errInvalidInput)
			}
			currency = it.Price.Currency
		}
		if cost, err = parseCost(in.Cost, currency); err != nil {
			return nil, logRepairOutput{}, err
		}
	}

	r, err := t.repairs.LogRepair(ctx, service.LogRepairInput{
		ItemID: itemID, Mode: in.Mode, Kind: in.Kind, Description: in.Description, Cost: cost, DoneBy: in.DoneBy,
		DroppedOn: dates[0], DueOn: dates[1], DoneOn: dates[2],
	})
	if err != nil {
		return nil, logRepairOutput{}, t.toolError(ctx, "log_repair", err)
	}
	out := logRepairOutput{Repair: toRepair(r, t.today(ctx))}
	if r.Open() {
		conflicts, err := t.repairs.RepairConflicts(ctx, service.RepairConflictsInput{ItemID: itemID, From: r.DroppedOn, Until: r.DueOn})
		if err != nil {
			return nil, logRepairOutput{}, t.toolError(ctx, "log_repair", err)
		}
		for _, c := range conflicts {
			day := affectedDay{Kind: c.Kind, Label: c.Label}
			if c.Date != nil {
				day.Date = c.Date.Format(time.DateOnly)
			}
			out.AffectedDays = append(out.AffectedDays, day)
		}
	}
	return nil, out, nil
}

func (t *tools) completeRepair(ctx context.Context, _ *mcp.CallToolRequest, in completeRepairInput) (*mcp.CallToolResult, repairOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, repairOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, repairOutput{}, err
	}
	dates, err := parseOptionalDates(in.DoneOn)
	if err != nil {
		return nil, repairOutput{}, err
	}
	var cost *service.Money
	if in.Cost != "" {
		currency := in.Currency
		if currency == "" {
			current, err := t.repairs.GetRepair(ctx, id)
			if err != nil {
				return nil, repairOutput{}, t.toolError(ctx, "complete_repair", err)
			}
			if currency, err = t.repairCurrency(ctx, current); err != nil {
				return nil, repairOutput{}, err
			}
		}
		if cost, err = parseCost(in.Cost, currency); err != nil {
			return nil, repairOutput{}, err
		}
	}

	r, err := t.repairs.CompleteRepair(ctx, service.CompleteRepairInput{ID: id, DoneOn: dates[0], Cost: cost, DoneBy: in.DoneBy})
	if err != nil {
		return nil, repairOutput{}, t.toolError(ctx, "complete_repair", err)
	}
	return nil, repairOutput{Repair: toRepair(r, t.today(ctx))}, nil
}

func (t *tools) repairCurrency(ctx context.Context, r service.Repair) (string, error) {
	if r.Cost != nil {
		return r.Cost.Currency, nil
	}
	it, err := t.items.GetItem(ctx, r.ItemID)
	if err != nil {
		return "", t.toolError(ctx, "complete_repair", err)
	}
	if it.Price == nil {
		return "", fmt.Errorf("%w: currency is required because the item has no price", errInvalidInput)
	}
	return it.Price.Currency, nil
}

func (t *tools) itemRepairs(ctx context.Context, it service.Item) ([]repair, error) {
	if t.repairs == nil {
		return nil, nil
	}
	repairs, err := t.repairs.ListItemRepairs(ctx, it.ID)
	if err != nil {
		return nil, t.toolError(ctx, "get_item", err)
	}
	today := t.today(ctx)
	out := make([]repair, len(repairs))
	for i, r := range repairs {
		out[i] = toRepair(r, today)
	}
	return out, nil
}

func parseCost(amount, currency string) (*service.Money, error) {
	cost, err := service.ParseMoney(strings.TrimSpace(amount), strings.ToUpper(strings.TrimSpace(currency)))
	if err != nil {
		return nil, fmt.Errorf("%w: cost must be a positive amount like 25.00", errInvalidInput)
	}
	return cost, nil
}

func parseOptionalDates(raw ...string) ([]*time.Time, error) {
	out := make([]*time.Time, len(raw))
	for i, r := range raw {
		if r == "" {
			continue
		}
		d, err := parseDate(r)
		if err != nil {
			return nil, err
		}
		out[i] = &d
	}
	return out, nil
}

func toRepair(r service.Repair, today time.Time) repair {
	out := repair{
		ID: r.ID.String(), Kind: r.Kind, Description: r.Description, DoneBy: r.DoneBy,
		Open: r.Open(), Overdue: r.Overdue(today), Photos: len(r.Photos),
	}
	if r.Cost != nil {
		out.Cost, out.Currency = r.Cost.Decimal(), r.Cost.Currency
	}
	for _, d := range []struct {
		on  *time.Time
		out *string
	}{{r.DroppedOn, &out.DroppedOn}, {r.DueOn, &out.DueOn}, {r.DoneOn, &out.DoneOn}} {
		if d.on != nil {
			*d.out = d.on.Format(time.DateOnly)
		}
	}
	return out
}
