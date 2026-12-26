package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func exportSections(ctx context.Context, q *db.Queries, export *service.Export) error {
	var err error
	if export.Repairs, err = exportRepairs(ctx, q); err != nil {
		return err
	}
	if export.ColourOverrides, err = exportColourOverrides(ctx, q); err != nil {
		return err
	}
	if export.InsightStates, err = exportInsightStates(ctx, q); err != nil {
		return err
	}
	if export.Collections, err = exportCollections(ctx, q); err != nil {
		return err
	}
	if export.Wishlist, err = exportWishlist(ctx, q); err != nil {
		return err
	}
	if export.Trips, err = exportTrips(ctx, q); err != nil {
		return err
	}
	if export.Achievements, err = exportAchievements(ctx, q); err != nil {
		return err
	}
	export.Fit, err = exportFit(ctx, q)
	return err
}

func exportItemLifecycle(item *service.ExportItem, row db.Item) {
	item.InWash = row.InWash
	item.InWashSince = timePtr(row.InWashSince)
	item.GroupID = uuidPtr(row.GroupID)
	item.ArchivedNote = ptrToString(row.ArchivedNote)
	item.CareAI = ptrToString(row.CareAi)
	item.FitCheckID = uuidPtr(row.FitCheckID)
	item.ArchiveDestination = ptrToString(row.ArchiveDestination)
	item.ArchiveWhy = ptrToString(row.ArchiveWhy)
	item.ArchiveAmount = exportMoney(row.ArchiveAmountMinor, row.ArchiveCurrency)
	item.LeftOn = dateString(row.LeftOn)
	item.Formality = ptrToString(row.Formality)
	item.FormalityReviewedAt = timePtr(row.FormalityReviewedAt)
}

func exportRepairs(ctx context.Context, q *db.Queries) ([]service.ExportRepair, error) {
	rows, err := q.ExportRepairs(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export repairs: %w", err)
	}
	repairs := make([]service.ExportRepair, len(rows))
	index := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		index[r.ID] = i
		repairs[i] = service.ExportRepair{
			ID: r.ID, ItemID: r.ItemID, Kind: r.Kind, Description: r.Description,
			Cost: exportMoney(r.CostMinor, r.Currency), DoneBy: ptrToString(r.DoneBy),
			DroppedOn: dateString(r.DroppedOn), DueOn: dateString(r.DueOn), DoneOn: dateString(r.DoneOn),
			CreatedAt: timeFromTimestamptz(r.CreatedAt), UpdatedAt: timeFromTimestamptz(r.UpdatedAt),
		}
	}
	photos, err := q.ExportRepairPhotos(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export repair photos: %w", err)
	}
	for _, p := range photos {
		if i, ok := index[p.RepairID]; ok {
			img := exportImage(p.ImageUrl)
			img.ID = p.ID
			repairs[i].Photos = append(repairs[i].Photos, service.ExportRepairPhoto{Stage: p.Stage, Image: *img})
		}
	}
	return repairs, nil
}

func exportColourOverrides(ctx context.Context, q *db.Queries) ([]service.ExportColourOverride, error) {
	rows, err := q.ExportColourOverrides(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export colour overrides: %w", err)
	}
	out := make([]service.ExportColourOverride, len(rows))
	for i, r := range rows {
		out[i] = service.ExportColourOverride{SwatchA: r.SwatchA, SwatchB: r.SwatchB, Verdict: r.Verdict, CreatedAt: timeFromTimestamptz(r.CreatedAt)}
	}
	return out, nil
}

func exportCollections(ctx context.Context, q *db.Queries) ([]service.ExportCollection, error) {
	rows, err := q.ExportCollections(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export collections: %w", err)
	}
	out := make([]service.ExportCollection, len(rows))
	index := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		index[r.ID] = i
		out[i] = service.ExportCollection{
			ID: r.ID, Name: r.Name, Description: r.Description, Season: ptrToString(r.Season),
			TargetCount: intFromInt32Ptr(r.TargetCount), Items: []service.ExportCollectionItem{},
			CreatedAt: timeFromTimestamptz(r.CreatedAt), UpdatedAt: timeFromTimestamptz(r.UpdatedAt),
		}
	}
	items, err := q.ExportCollectionItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export collection items: %w", err)
	}
	for _, it := range items {
		if i, ok := index[it.CollectionID]; ok {
			out[i].Items = append(out[i].Items, service.ExportCollectionItem{ItemID: it.ItemID, AddedAt: timeFromTimestamptz(it.AddedAt)})
		}
	}
	return out, nil
}

func exportWishlist(ctx context.Context, q *db.Queries) ([]service.ExportWant, error) {
	rows, err := q.ExportWants(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wishlist: %w", err)
	}
	wants := make([]service.ExportWant, len(rows))
	index := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		index[r.ID] = i
		wants[i] = service.ExportWant{
			ID: r.ID, Kind: r.Kind, Name: r.Name, Notes: r.Notes, Brand: ptrToString(r.Brand),
			Category: ptrToString(r.Category), SizeSystem: ptrToString(r.SizeSystem), SizeValue: ptrToString(r.SizeValue),
			FitLine: ptrToString(r.FitLine), Swatch: r.Swatch, Formality: r.Formality, CreatedAt: timeFromTimestamptz(r.CreatedAt),
		}
	}

	links, err := q.ExportWantLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wishlist links: %w", err)
	}
	type linkRef struct{ want, link int }
	linkIndex := make(map[uuid.UUID]linkRef, len(links))
	for _, l := range links {
		i, ok := index[l.WantID]
		if !ok {
			continue
		}
		linkIndex[l.ID] = linkRef{want: i, link: len(wants[i].Links)}
		wants[i].Links = append(wants[i].Links, service.ExportWantLink{
			ID: l.ID, URL: l.Url, Price: exportMoney(l.PriceMinor, l.Currency), CheckedAt: timePtr(l.CheckedAt),
			PreviewTitle: ptrToString(l.PreviewTitle), HasPreviewImage: l.HasPreviewImage, Brand: ptrToString(l.Brand),
			CreatedAt: timeFromTimestamptz(l.CreatedAt),
		})
	}

	images, err := q.ExportWantLinkImages(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wishlist link images: %w", err)
	}
	for _, img := range images {
		if ref, ok := linkIndex[img.LinkID]; ok {
			wants[ref.want].Links[ref.link].PreviewImage = &service.ExportImage{ContentType: img.ContentType, Data: img.Data}
		}
	}

	photos, err := q.ExportWantPhotos(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wishlist photos: %w", err)
	}
	for _, p := range photos {
		if i, ok := index[p.WantID]; ok {
			wants[i].Photos = append(wants[i].Photos, service.ExportWantPhoto{
				LinkID: uuidPtr(p.LinkID),
				Image:  service.ExportImage{ID: p.ID, ContentType: p.ContentType, Data: p.Data},
			})
		}
	}
	return wants, nil
}

func exportTrips(ctx context.Context, q *db.Queries) ([]service.ExportTrip, error) {
	rows, err := q.ExportTrips(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export trips: %w", err)
	}
	trips := make([]service.ExportTrip, len(rows))
	index := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		index[r.ID] = i
		trips[i] = service.ExportTrip{
			ID: r.ID, Destination: r.Destination, DepartOn: dateString(r.DepartOn), ReturnOn: dateString(r.ReturnOn),
			Bag: r.Bag, ShoeCap: r.ShoeCap, Prompt: r.Prompt, PlanVersion: r.PlanVersion, WashPromptDismissed: r.WashPromptDismissed,
		}
		if r.Latitude != nil && r.Longitude != nil {
			trips[i].Location = &service.ExportTripLocation{Latitude: *r.Latitude, Longitude: *r.Longitude}
		}
	}

	items, err := q.ExportTripItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export trip items: %w", err)
	}
	for _, it := range items {
		if i, ok := index[it.TripID]; ok {
			trips[i].Items = append(trips[i].Items, service.ExportTripItem{ItemID: it.ItemID, Extra: it.Extra, Worn: it.Worn, Packed: it.Packed, LaundryIgnored: it.LaundryIgnored})
		}
	}
	looks, err := q.ExportTripLooks(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export trip looks: %w", err)
	}
	for _, l := range looks {
		if i, ok := index[l.TripID]; ok {
			look := service.ExportTripLook{Date: dateString(l.LookDate), Title: l.Title}
			if len(l.ItemIds) > 0 {
				look.ItemIDs = l.ItemIds
			}
			trips[i].Looks = append(trips[i].Looks, look)
		}
	}
	drafts, err := q.ExportTripDayDrafts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export trip day drafts: %w", err)
	}
	for _, d := range drafts {
		if i, ok := index[d.TripID]; ok {
			trips[i].DayDrafts = append(trips[i].DayDrafts, service.ExportTripDayDraft{Day: dateString(d.Day), OutfitID: d.OutfitID})
		}
	}
	return trips, nil
}

func exportFit(ctx context.Context, q *db.Queries) (service.ExportFitData, error) {
	fit := service.ExportFitData{Guides: []service.ExportFitGuide{}, Rules: []service.ExportFitRule{}, Checks: []service.ExportFitCheck{}, Events: []service.ExportFitEvent{}}

	guides, err := q.ExportFitGuides(ctx)
	if err != nil {
		return fit, fmt.Errorf("failed to export fit guides: %w", err)
	}
	for _, g := range guides {
		guide := service.ExportFitGuide{
			ID: g.ID, Category: g.Category, ItemID: uuidPtr(g.ItemID), Kind: g.Kind, URL: ptrToString(g.Url),
			Title: g.Title, Content: ptrToString(g.Content), CreatedAt: timeFromTimestamptz(g.CreatedAt),
		}
		if key := ptrToString(g.ImageKey); key != "" {
			guide.Image = &service.ExportImage{Key: strings.TrimPrefix(key, "/images/"), URL: fmt.Sprintf("/images/%s", strings.TrimPrefix(key, "/images/"))}
		}
		fit.Guides = append(fit.Guides, guide)
	}

	rules, err := q.ExportFitRules(ctx)
	if err != nil {
		return fit, fmt.Errorf("failed to export fit rules: %w", err)
	}
	for _, r := range rules {
		fit.Rules = append(fit.Rules, service.ExportFitRule{
			ID: r.ID, Category: r.Category, Position: int(r.Position), Name: r.Name, Rule: r.Rule,
			GuideID: uuidPtr(r.GuideID), CreatedAt: timeFromTimestamptz(r.CreatedAt),
		})
	}

	checks, err := q.ExportFitChecks(ctx)
	if err != nil {
		return fit, fmt.Errorf("failed to export fit checks: %w", err)
	}
	for _, c := range checks {
		fit.Checks = append(fit.Checks, service.ExportFitCheck{
			ID: c.ID, ItemID: c.ItemID, Status: c.Status, Level: optionalInt(c.Level), Verdict: ptrToString(c.Verdict),
			Tip: ptrToString(c.Tip), Findings: c.Findings, Rules: c.Rules, SavedLevel: optionalInt(c.SavedLevel),
			CreatedAt: timeFromTimestamptz(c.CreatedAt), FinishedAt: timePtr(c.FinishedAt),
		})
	}

	events, err := q.ExportFitEvents(ctx)
	if err != nil {
		return fit, fmt.Errorf("failed to export fit events: %w", err)
	}
	for _, e := range events {
		fit.Events = append(fit.Events, service.ExportFitEvent{
			ID: e.ID, ItemID: e.ItemID, Level: optionalInt(e.Level), SetBy: ptrToString(e.SetBy),
			CheckID: uuidPtr(e.CheckID), CreatedAt: timeFromTimestamptz(e.CreatedAt),
		})
	}
	return fit, nil
}

func exportMoney(minor *int64, currency *string) *service.ExportMoney {
	if minor == nil || currency == nil {
		return nil
	}
	return &service.ExportMoney{Minor: *minor, Currency: *currency}
}

func exportInsightStates(ctx context.Context, q *db.Queries) ([]service.ExportInsightState, error) {
	rows, err := q.ExportInsightStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export insight states: %w", err)
	}
	out := make([]service.ExportInsightState, len(rows))
	for i, r := range rows {
		out[i] = service.ExportInsightState{
			Key: r.InsightKey, Rule: r.Rule, State: r.State, Action: ptrToString(r.Action), SnoozeUntil: dateString(r.SnoozeUntil),
			CreatedAt: timeFromTimestamptz(r.CreatedAt), UpdatedAt: timeFromTimestamptz(r.UpdatedAt),
		}
	}
	return out, nil
}

func exportAchievements(ctx context.Context, q *db.Queries) ([]service.ExportAchievement, error) {
	rows, err := q.ExportAchievements(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export achievements: %w", err)
	}
	out := make([]service.ExportAchievement, len(rows))
	for i, r := range rows {
		out[i] = service.ExportAchievement{
			Kind: r.Kind, RefKey: r.RefKey, ItemID: uuidPtr(r.ItemID), OutfitID: uuidPtr(r.OutfitID), TripID: uuidPtr(r.TripID),
			Payload: r.Payload, EarnedOn: dateString(r.EarnedOn), SeenAt: timePtr(r.SeenAt), CreatedAt: timeFromTimestamptz(r.CreatedAt),
		}
	}
	return out, nil
}

func timePtr(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	v := ts.Time
	return &v
}

func dateString(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}
