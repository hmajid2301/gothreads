package mcp

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

const clearLaundryThreshold = -1

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func (t *tools) registerItems(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_item", Annotations: &mcp.ToolAnnotations{Title: "Create item", DestructiveHint: new(false), OpenWorldHint: new(true)},
		Description: fmt.Sprintf("Add an item to the wardrobe from its details, without reading a shop page. Needs a name and category. %s"+
			"The first photo to finish processing becomes the cover unless one sets make_cover. The item is created even when a photo fails. "+
			"%s Set quantity instead: it creates that many items in one copy group under the same name (photos attach to the first). "+
			"Returns the item with copy_count and its copies' ids. Requires write access.", photosHelp, copiesHelp),
	}, t.createItem)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_item",
		Annotations: &mcp.ToolAnnotations{
			Title: "Update item", DestructiveHint: new(true), OpenWorldHint: new(true),
		},
		Description: fmt.Sprintf("Edit an item. Only the fields you send change; an empty string, empty object or empty list clears one. "+
			"materials replaces the whole list, so send every material from get_item with its part. "+
			"Changing category may also need a new size (or {} to clear it) when the stored size system doesn't fit the new category. "+
			"Saving fields publishes a draft. %s"+
			"Photos are appended and never replace or remove existing ones. "+
			"Returns the updated item. Requires write access.", photosHelp),
	}, t.updateItem)
}

type priceInput struct {
	Amount   string `json:"amount,omitempty" jsonschema:"decimal of 0 or more like 79.99; empty clears the price"`
	Currency string `json:"currency,omitempty" jsonschema:"ISO 4217 like GBP; defaults to the item's current price currency"`
}

type materialInput struct {
	Name    string `json:"name" jsonschema:"≤50 chars, e.g. Cotton"`
	Percent *int   `json:"percent,omitempty" jsonschema:"1-100"`
	Part    string `json:"part,omitempty" jsonschema:"≤30 chars, e.g. Lining"`
}

type itemFields struct {
	Name             *string         `json:"name,omitempty" jsonschema:"≤255 chars"`
	Description      *string         `json:"description,omitempty" jsonschema:"≤1000 chars"`
	Category         *string         `json:"category,omitempty" jsonschema:"Tops, Bottoms, Shoes, Outerwear, Accessories or Dresses"`
	Brand            *string         `json:"brand,omitempty" jsonschema:"≤100 chars"`
	Color            *string         `json:"color,omitempty" jsonschema:"free-text colour, ≤50 chars"`
	ColorSwatch      *string         `json:"color_swatch,omitempty" jsonschema:"Beige, Black, Blue, Brown, Burgundy, Green, Grey, Light blue, Navy, Orange, Pattern, Pink, Purple, Red, Stripes, White or Yellow"`
	Size             *sizeInput      `json:"size,omitempty" jsonschema:"main size in a system the category uses; replacing it drops extra sizes; {} clears it"`
	Price            *priceInput     `json:"price,omitempty"`
	Retailer         *string         `json:"retailer,omitempty" jsonschema:"≤100 chars"`
	SourceURL        *string         `json:"source_url,omitempty" jsonschema:"http(s) product link, ≤2048 chars"`
	AccessoryType    *string         `json:"accessory_type,omitempty" jsonschema:"Accessories only: Bag, Belt, Hat, Scarf, Jewellery, Watch, Sunglasses, Gloves, Tie, Socks or Other"`
	OuterwearType    *string         `json:"outerwear_type,omitempty" jsonschema:"Outerwear only: Jumper, Cardigan, Hoodie, Sweatshirt, Fleece, Gilet, Jacket, Coat, Blazer, Suit, Raincoat or Other"`
	Formality        *string         `json:"formality,omitempty" jsonschema:"casual, smart_casual, smart or formal"`
	Pattern          *string         `json:"pattern,omitempty" jsonschema:"none, stripes, pinstripe, check, gingham, houndstooth, herringbone, polka_dot, floral, camo, leopard, paisley, knit or other; left empty it is guessed from the name and colour"`
	Materials        []materialInput `json:"materials,omitempty" jsonschema:"up to 10; replaces the whole list; percentages per part add up to at most 100"`
	WashingDetails   *string         `json:"washing_details,omitempty" jsonschema:"≤2000 chars"`
	AcquiredOn       *string         `json:"acquired_on,omitempty" jsonschema:"YYYY-MM-DD, not in the future"`
	LaundryThreshold *int            `json:"laundry_threshold,omitempty" jsonschema:"wears between washes, 0 (never wash) to 30; -1 uses the category default"`
	OutdoorLayer     *string         `json:"outdoor_layer,omitempty" jsonschema:"yes or no to override whether it counts as an outdoor layer; empty uses the default"`
	Seasons          []string        `json:"seasons,omitempty" jsonschema:"subset of spring, summer, autumn, winter"`
}

type updateItemInput struct {
	ID string `json:"id" jsonschema:"UUID"`
	itemFields
	Photos []photoInput `json:"photos,omitempty" jsonschema:"photos to append"`
}

type createItemInput struct {
	itemFields
	Quantity *int         `json:"quantity,omitempty" jsonschema:"how many identical ones you own, 1-12, default 1"`
	Photos   []photoInput `json:"photos,omitempty" jsonschema:"photos to attach"`
}

func (t *tools) updateItem(ctx context.Context, _ *mcp.CallToolRequest, in updateItemInput) (*mcp.CallToolResult, itemWithPhotos, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, itemWithPhotos{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, itemWithPhotos{}, err
	}
	if in.empty() && len(in.Photos) == 0 {
		return nil, itemWithPhotos{}, fmt.Errorf("%w: send at least one field to change", errInvalidInput)
	}
	fields, err := t.parseItemFields(ctx, in.itemFields)
	if err != nil {
		return nil, itemWithPhotos{}, err
	}
	photos, err := parsePhotos(in.Photos)
	if err != nil {
		return nil, itemWithPhotos{}, t.toolError(ctx, "update_item", err)
	}
	current, err := t.items.GetItem(ctx, id)
	if err != nil {
		return nil, itemWithPhotos{}, t.toolError(ctx, "update_item", err)
	}
	if !in.empty() {
		update := toUpdateItemInput(current)
		if err := fields.apply(&update, current); err != nil {
			return nil, itemWithPhotos{}, err
		}
		if update.Category == "" {
			return nil, itemWithPhotos{}, fmt.Errorf("%w: set a category to publish this draft", errInvalidInput)
		}
		if _, err := t.items.UpdateItem(ctx, id, update); err != nil {
			return nil, itemWithPhotos{}, t.toolError(ctx, "update_item", err)
		}
	}
	return t.itemWithPhotos(ctx, itemWithPhotosInput{tool: "update_item", id: id, uploads: t.addPhotos(ctx, id, photos)})
}

func (t *tools) createItem(ctx context.Context, _ *mcp.CallToolRequest, in createItemInput) (*mcp.CallToolResult, itemWithPhotos, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, itemWithPhotos{}, err
	}
	if in.Name == nil {
		in.Name = new("")
	}
	if in.Category == nil {
		in.Category = new("")
	}
	quantity := 0
	if in.Quantity != nil {
		if *in.Quantity < 1 || *in.Quantity > service.MaxCopies {
			return nil, itemWithPhotos{}, fmt.Errorf("%w: quantity must be 1 to %d", errInvalidInput, service.MaxCopies)
		}
		quantity = *in.Quantity
	}
	fields, err := t.parseItemFields(ctx, in.itemFields)
	if err != nil {
		return nil, itemWithPhotos{}, err
	}
	photos, err := parsePhotos(in.Photos)
	if err != nil {
		return nil, itemWithPhotos{}, t.toolError(ctx, "create_item", err)
	}
	var draft service.UpdateItemInput
	if err := fields.apply(&draft, service.Item{}); err != nil {
		return nil, itemWithPhotos{}, err
	}
	user := identity.MustGetFromContext(ctx)
	created, err := t.items.CreateItem(ctx, user.UserID, service.CreateItemInput{
		Name: draft.Name, Description: draft.Description, Category: draft.Category, Brand: draft.Brand, Color: draft.Color,
		ColorSwatch: draft.ColorSwatch, Size: draft.Size, Price: draft.Price, Retailer: draft.Retailer, SourceURL: draft.SourceURL,
		AccessoryType: draft.AccessoryType, OuterwearType: draft.OuterwearType, Formality: draft.Formality, Pattern: draft.Pattern,
		Materials: draft.Materials, WashingDetails: draft.WashingDetails, AcquiredOn: draft.AcquiredOn,
		LaundryThreshold: draft.LaundryThreshold, OutdoorLayer: draft.OutdoorLayer, Seasons: draft.Seasons, Quantity: quantity,
	})
	if err != nil {
		return nil, itemWithPhotos{}, t.toolError(ctx, "create_item", err)
	}
	return t.itemWithPhotos(ctx, itemWithPhotosInput{tool: "create_item", id: created.ID, uploads: t.addPhotos(ctx, created.ID, photos)})
}

type itemWithPhotosInput struct {
	tool    string
	id      uuid.UUID
	uploads []photoResult
}

func (t *tools) itemWithPhotos(ctx context.Context, in itemWithPhotosInput) (*mcp.CallToolResult, itemWithPhotos, error) {
	_, out, err := t.itemDetail(ctx, in.tool, in.id)
	if err != nil {
		return nil, itemWithPhotos{}, err
	}
	return nil, itemWithPhotos{item: out, PhotoUploads: in.uploads}, nil
}

// toUpdateItemInput leaves ImageURL and CareInstructions unset because UpdateItem keeps the stored
// values for those, and resending the image would queue a needless re-embed.
func toUpdateItemInput(it service.Item) service.UpdateItemInput {
	return service.UpdateItemInput{
		Name: it.Name, Description: it.Description, Category: it.Category, Brand: it.Brand, Color: it.Color, ColorSwatch: it.ColorSwatch,
		Size: it.Size, Price: it.Price, Retailer: it.Retailer, SourceURL: it.SourceURL, AccessoryType: it.AccessoryType,
		OuterwearType: it.OuterwearType, Formality: it.Formality, Pattern: it.Pattern, Materials: it.Materials,
		WashingDetails: it.WashingDetails, AcquiredOn: it.AcquiredOn, LaundryThreshold: it.LaundryThreshold,
		OutdoorLayer: it.OutdoorLayer, Seasons: it.Seasons,
	}
}

func (f itemFields) empty() bool {
	return f.Name == nil && f.Description == nil && f.Category == nil && f.Brand == nil && f.Color == nil && f.ColorSwatch == nil &&
		f.Size == nil && f.Price == nil && f.Retailer == nil && f.SourceURL == nil && f.AccessoryType == nil && f.OuterwearType == nil &&
		f.Formality == nil && f.Pattern == nil && f.Materials == nil && f.WashingDetails == nil && f.AcquiredOn == nil &&
		f.LaundryThreshold == nil && f.OutdoorLayer == nil && f.Seasons == nil
}

type parsedItemFields struct {
	in            itemFields
	category      *string
	swatch        *string
	accessoryType *string
	outerwearType *string
	formality     *string
	pattern       *string
	acquiredOn    **time.Time
	threshold     **int
	outdoorLayer  **bool
	seasons       []string
	materials     []service.Material
}

func (t *tools) parseItemFields(ctx context.Context, in itemFields) (parsedItemFields, error) {
	out := parsedItemFields{in: in}
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return out, fmt.Errorf("%w: name can't be empty", errInvalidInput)
		}
		in.Name = &trimmed
		out.in.Name = &trimmed
	}
	for _, f := range []struct {
		name  string
		value *string
		limit int
	}{
		{"name", in.Name, 255},
		{"description", in.Description, 1000},
		{"brand", in.Brand, 100},
		{"color", in.Color, 50},
		{"retailer", in.Retailer, 100},
		{"source_url", in.SourceURL, 2048},
		{"washing_details", in.WashingDetails, 2000},
	} {
		if f.value != nil && len([]rune(*f.value)) > f.limit {
			return out, fmt.Errorf("%w: %s must be at most %d characters", errInvalidInput, f.name, f.limit)
		}
	}
	if in.Category != nil {
		c, err := optionalCategory(*in.Category)
		if err != nil || c == "" {
			return out, fmt.Errorf("%w: category must be one of: %s", errInvalidInput, strings.Join(service.ItemCategories, ", "))
		}
		out.category = &c
	}
	var err error
	if out.swatch, err = parseOptional(in.ColorSwatch, optionalSwatch); err != nil {
		return out, err
	}
	if out.formality, err = parseOptional(in.Formality, func(raw string) (string, error) { return optionalFormality(raw, false) }); err != nil {
		return out, err
	}
	if out.pattern, err = parseOptional(in.Pattern, func(raw string) (string, error) { return optionalPattern(raw, false) }); err != nil {
		return out, err
	}
	if out.accessoryType, err = parseOptional(in.AccessoryType, oneOf("accessory_type", service.AccessoryTypes)); err != nil {
		return out, err
	}
	if out.outerwearType, err = parseOptional(in.OuterwearType, oneOf("outerwear_type", service.OuterwearTypes)); err != nil {
		return out, err
	}
	if in.SourceURL != nil && *in.SourceURL != "" {
		if u, err := url.Parse(*in.SourceURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return out, fmt.Errorf("%w: source_url must be an http or https link", errInvalidInput)
		}
	}
	if in.Price != nil && in.Price.Amount != "" {
		if money, err := service.ParseMoney(strings.TrimSpace(in.Price.Amount), ""); err != nil || money == nil {
			return out, fmt.Errorf("%w: amount must be 0 or more, like 79.99", errInvalidInput)
		}
		if c := strings.ToUpper(strings.TrimSpace(in.Price.Currency)); c != "" && !currencyCode.MatchString(c) {
			return out, fmt.Errorf("%w: currency must be a 3-letter ISO 4217 code", errInvalidInput)
		}
	}
	if in.AcquiredOn != nil {
		var day *time.Time
		if *in.AcquiredOn != "" {
			d, err := parseDate(*in.AcquiredOn)
			if err != nil {
				return out, err
			}
			if d.After(t.today(ctx)) {
				return out, fmt.Errorf("%w: acquired_on can't be in the future", errInvalidInput)
			}
			day = &d
		}
		out.acquiredOn = &day
	}
	if in.LaundryThreshold != nil {
		n := *in.LaundryThreshold
		var threshold *int
		switch {
		case n == clearLaundryThreshold:
		case n >= service.NeverWashThreshold && n <= service.MaxLaundryThreshold:
			threshold = &n
		default:
			return out, fmt.Errorf("%w: laundry_threshold must be -1 (category default) or %d to %d", errInvalidInput, service.NeverWashThreshold, service.MaxLaundryThreshold)
		}
		out.threshold = &threshold
	}
	if in.OutdoorLayer != nil {
		var layer *bool
		switch strings.ToLower(strings.TrimSpace(*in.OutdoorLayer)) {
		case "":
		case "yes":
			layer = new(true)
		case "no":
			layer = new(false)
		default:
			return out, fmt.Errorf("%w: outdoor_layer must be yes, no or empty", errInvalidInput)
		}
		out.outdoorLayer = &layer
	}
	if in.Seasons != nil {
		out.seasons = make([]string, 0, len(in.Seasons))
		for _, raw := range in.Seasons {
			s, err := optionalSeason(strings.ToLower(strings.TrimSpace(raw)))
			if err != nil || s == "" {
				return out, fmt.Errorf("%w: season must be spring, summer, autumn or winter", errInvalidInput)
			}
			out.seasons = append(out.seasons, s)
		}
	}
	if in.Materials != nil {
		out.materials = make([]service.Material, len(in.Materials))
		for i, m := range in.Materials {
			out.materials[i] = service.Material{Name: m.Name, Percent: m.Percent, Part: m.Part}
		}
	}
	return out, nil
}

func (p parsedItemFields) apply(dst *service.UpdateItemInput, current service.Item) error {
	overlay(&dst.Name, p.in.Name)
	overlay(&dst.Description, p.in.Description)
	overlay(&dst.Category, p.category)
	overlay(&dst.Brand, p.in.Brand)
	overlay(&dst.Color, p.in.Color)
	overlay(&dst.ColorSwatch, p.swatch)
	overlay(&dst.Retailer, p.in.Retailer)
	overlay(&dst.SourceURL, p.in.SourceURL)
	overlay(&dst.AccessoryType, p.accessoryType)
	overlay(&dst.OuterwearType, p.outerwearType)
	overlay(&dst.Formality, p.formality)
	overlay(&dst.Pattern, p.pattern)
	overlay(&dst.WashingDetails, p.in.WashingDetails)
	overlay(&dst.AcquiredOn, p.acquiredOn)
	overlay(&dst.LaundryThreshold, p.threshold)
	overlay(&dst.OutdoorLayer, p.outdoorLayer)
	if p.seasons != nil {
		dst.Seasons = p.seasons
	}
	if p.materials != nil {
		dst.Materials = p.materials
	}
	if p.in.Size != nil {
		dst.Size = service.ItemSize{}
		if main := p.in.Size.size(); main != nil {
			dst.Size = service.ItemSize{Main: main, Fit: current.Size.Fit, FitNote: current.Size.FitNote}
		}
	}
	if price := p.in.Price; price != nil {
		money, err := mergePrice(*price, current.Price)
		if err != nil {
			return err
		}
		dst.Price = money
	}
	if p.accessoryType != nil && *p.accessoryType != "" && dst.Category != "Accessories" {
		return fmt.Errorf("%w: accessory_type only applies to Accessories", errInvalidInput)
	}
	if p.outerwearType != nil && *p.outerwearType != "" && dst.Category != "Outerwear" {
		return fmt.Errorf("%w: outerwear_type only applies to Outerwear", errInvalidInput)
	}
	return nil
}

func mergePrice(in priceInput, current *service.Money) (*service.Money, error) {
	amount := strings.TrimSpace(in.Amount)
	if amount == "" {
		return nil, nil
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" && current != nil {
		currency = current.Currency
	}
	if currency == "" {
		return nil, fmt.Errorf("%w: currency is required because the item has no price", errInvalidInput)
	}
	money, err := service.ParseMoney(amount, currency)
	if err != nil {
		return nil, fmt.Errorf("%w: amount must be 0 or more, like 79.99", errInvalidInput)
	}
	return money, nil
}

func parseOptional(raw *string, parse func(string) (string, error)) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	v, err := parse(*raw)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func oneOf(field string, values []string) func(string) (string, error) {
	return func(raw string) (string, error) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return "", nil
		}
		if i := slices.IndexFunc(values, func(v string) bool { return strings.EqualFold(v, raw) }); i >= 0 {
			return values[i], nil
		}
		return "", fmt.Errorf("%w: %s must be one of: %s", errInvalidInput, field, strings.Join(values, ", "))
	}
}
