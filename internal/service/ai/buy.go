package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openai/openai-go"
)

const (
	maxPurchasePairable   = 30
	maxPurchaseSameItems  = 25
	systemPurchaseAdvisor = "You are an honest personal stylist helping someone decide whether to buy a piece of clothing and which size to get. You care about how much they will actually wear it."
)

type PurchaseProduct struct {
	Title       string
	Brand       string
	Category    string
	Price       string
	Materials   string
	Description string
	SizeChart   string
}

type PurchaseItem struct {
	ID          string
	Name        string
	Category    string
	Colour      string
	Brand       string
	Wears       int
	CostPerWear string
}

type PurchaseMoney struct {
	ExpectedWears    float64
	CostPerWear      string
	CategoryAvgWears float64
	WardrobeAvgWears float64
}

type PurchaseInput struct {
	Product       PurchaseProduct
	Measurements  []string
	MySizes       []string
	SizeHints     []string
	SameCategory  []PurchaseItem
	Pairable      []PurchaseItem
	Money         PurchaseMoney
	TopCategories []string

	NewOutfits           int
	NewOutfitsUpperBound bool
	NewOutfitsKnown      bool
}

type PurchaseSize struct {
	Value      string `json:"value" jsonschema:"description=Recommended size label exactly as the shop writes it or empty if you cannot tell"`
	System     string `json:"system" jsonschema:"description=Size system such as letter or uk or eu or us or waist_leg"`
	Confidence string `json:"confidence" jsonschema:"enum=high,enum=low,enum=none"`
	Why        string `json:"why" jsonschema:"description=One short sentence naming the measurement or usual size that decided it"`
}

type PurchaseVerdict struct {
	Verdict   string       `json:"verdict" jsonschema:"enum=buy,enum=maybe,enum=skip"`
	Reason    string       `json:"reason" jsonschema:"description=One sentence explaining the verdict"`
	Size      PurchaseSize `json:"size"`
	PairsWith []string     `json:"pairs_with" jsonschema:"description=Up to 4 ids from the OWNED ITEMS list that this would be worn with"`
	SimilarTo []string     `json:"similar_to" jsonschema:"description=Up to 3 ids from the SAME CATEGORY list that it would duplicate"`
	Notes     []string     `json:"notes" jsonschema:"description=Up to 3 short practical notes"`
}

const purchasePrompt = `Should I buy this? Weigh two things:
1. Wardrobe fit: does it fill a gap or duplicate something I own, how many owned items it pairs with, and whether I actually wear this kind of item (look at the wear counts).
2. Money: the expected cost per wear below, compared with what I pay per wear for similar items.
Then recommend a size.

Rules:
- Only use ids that appear in square brackets in the lists below.
- Do not do arithmetic. Use the cost-per-wear and wear numbers given.
- If there is NO SIZE CHART FOUND, size confidence must be "low" (based on usual sizes) or "none".
- If there are no measurements and no usual sizes, size confidence must be "none" and value empty.
- "buy" only if it fills a real gap or I wear this kind of item a lot. "skip" if it mostly duplicates well-worn items or this kind of item rarely gets worn.

PRODUCT:
%s

SIZE CHART:
%s

ME:
%s

MONEY:
%s

SAME CATEGORY (what I already own like this):
%s

OWNED ITEMS (for pairing):
%s

Respond with JSON matching this schema:
%s`

func buildPurchasePrompt(in PurchaseInput) string {
	var product strings.Builder
	p := in.Product
	fmt.Fprintf(&product, "Title: %s\n", orUnknown(p.Title))
	fmt.Fprintf(&product, "Brand: %s\n", orUnknown(p.Brand))
	fmt.Fprintf(&product, "Category: %s\n", orUnknown(p.Category))
	fmt.Fprintf(&product, "Price: %s\n", orUnknown(p.Price))
	if p.Materials != "" {
		fmt.Fprintf(&product, "Materials: %s\n", p.Materials)
	}
	if p.Description != "" {
		fmt.Fprintf(&product, "Description: %s\n", truncateRunes(p.Description, 600))
	}
	if in.NewOutfitsKnown {
		fmt.Fprintf(&product, "Adding this would make %d new outfit combinations", in.NewOutfits)
		if in.NewOutfitsUpperBound {
			product.WriteString(" (an upper bound when formality is unknown)")
		}
		product.WriteString("\n")
	}

	chart := p.SizeChart
	if strings.TrimSpace(chart) == "" {
		chart = "NO SIZE CHART FOUND"
	}

	var me strings.Builder
	fmt.Fprintf(&me, "Measurements: %s\n", listOrNone(in.Measurements))
	fmt.Fprintf(&me, "Usual sizes: %s\n", listOrNone(in.MySizes))
	if len(in.SizeHints) > 0 {
		fmt.Fprintf(&me, "Fit notes: %s\n", strings.Join(in.SizeHints, "; "))
	}
	if len(in.TopCategories) > 0 {
		fmt.Fprintf(&me, "Most worn categories: %s\n", strings.Join(in.TopCategories, ", "))
	}

	var money strings.Builder
	fmt.Fprintf(&money, "Expected wears: %.1f (average for this category %.1f, whole wardrobe %.1f)\n", in.Money.ExpectedWears, in.Money.CategoryAvgWears, in.Money.WardrobeAvgWears)
	fmt.Fprintf(&money, "Expected cost per wear: %s\n", orUnknown(in.Money.CostPerWear))

	return fmt.Sprintf(purchasePrompt,
		strings.TrimSpace(product.String()),
		chart,
		strings.TrimSpace(me.String()),
		strings.TrimSpace(money.String()),
		itemLines(in.SameCategory, maxPurchaseSameItems, true),
		itemLines(in.Pairable, maxPurchasePairable, false),
		schemaString(PurchaseVerdict{}),
	)
}

func itemLines(items []PurchaseItem, limit int, withWear bool) string {
	if len(items) == 0 {
		return "none"
	}
	var b strings.Builder
	for i, item := range items {
		if i == limit {
			break
		}
		fmt.Fprintf(&b, "- [%s] %s (%s, %s", item.ID, item.Name, item.Category, item.Colour)
		if item.Brand != "" {
			fmt.Fprintf(&b, ", %s", item.Brand)
		}
		if withWear {
			fmt.Fprintf(&b, ", worn %d", item.Wears)
			if item.CostPerWear != "" {
				fmt.Fprintf(&b, ", %s per wear", item.CostPerWear)
			}
		}
		b.WriteString(")\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown"
	}
	return s
}

func listOrNone(values []string) string {
	if len(values) == 0 {
		return "none recorded"
	}
	return strings.Join(values, "; ")
}

func parsePurchaseVerdict(response string) (PurchaseVerdict, bool) {
	jsonStr, ok := extractJSONObject(response)
	if !ok {
		return PurchaseVerdict{}, false
	}
	var v PurchaseVerdict
	if err := json.Unmarshal([]byte(jsonStr), &v); err != nil || strings.TrimSpace(v.Verdict) == "" {
		return PurchaseVerdict{}, false
	}
	return v, true
}

func (c *AIClient) CheckPurchase(ctx context.Context, in PurchaseInput) (PurchaseVerdict, error) {
	params := openai.ChatCompletionNewParams{
		Model:          c.textModel,
		ResponseFormat: jsonObjectResponseFormat(),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemPurchaseAdvisor),
			openai.UserMessage(buildPurchasePrompt(in)),
		},
	}
	return retryOnce(func() (PurchaseVerdict, error) {
		text, err := c.completeJSON(ctx, params)
		if err != nil {
			return PurchaseVerdict{}, err
		}
		v, ok := parsePurchaseVerdict(text)
		if !ok {
			c.logRejectedReply(ctx, modelReply{model: params.Model, text: text})
			return PurchaseVerdict{}, fmt.Errorf("failed to check purchase: %w", ErrUnparsableResponse)
		}
		return v, nil
	})
}
