package productpage

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitCareEvidenceDetectsARIATab(t *testing.T) {
	evidence := readCareEvidence([]byte(`<main><a role="tab" aria-controls="care">Care</a><div id="care" role="tabpanel" hidden></div></main>`))
	require.True(t, evidence.careControl)
	require.Empty(t, evidence.care)
}

func TestUnitProductCareEvidence(t *testing.T) {
	const flight = `rec:{"productName":"Trousers","collectionComposition":{"garmentParts":[{"garmentPart":{"garmentPartName":"Main fabric"},"materials":[{"materialName":"Organic cotton","percentage":100}]}]},"care":{"washing":{"careInstructions":[{"instruction":"Machine wash inside out at max 30°C"}]},"drying":{"careInstructions":[{"instruction":"Do not tumble dry"}]}}}`
	payload, err := json.Marshal([]any{1, flight})
	require.NoError(t, err)
	const late = `<main><section><button aria-controls="details">Fabric &amp; composition</button><div id="details" hidden><p>Shell: 80% wool</p><p>Lining: 100% cotton</p></div></section><details><summary>Care</summary><ul><li>Hand wash cold</li><li>Dry flat in shade</li></ul></details></main>`
	for _, tt := range []struct {
		name    string
		body    string
		want    []string
		exclude []string
	}{
		{name: "collapsed panels beyond the general text budget", body: late, want: []string{"Materials evidence:", "Shell: 80% wool", "Lining: 100% cotton", "Care evidence:", "Hand wash cold", "Dry flat in shade"}},
		{name: "structured product data", body: fmt.Sprintf(`<main><h1>Trousers</h1></main><script>self.__next_f.push(%s)</script>`, payload), want: []string{"Materials evidence:", "Main fabric", "100% Organic cotton", "Care evidence:", "Do not tumble dry", "Machine wash inside out at max 30°C"}, exclude: []string{"__next_f", "garmentParts"}},
		{name: "separate care paragraphs", body: `<main><h1>Trousers</h1><h2>Care</h2><p>Hand wash cold</p><p>Dry flat</p><h2>Delivery</h2><p>Ships tomorrow</p></main>`, want: []string{"Care evidence:\nHand wash cold\nDry flat"}},
		{name: "embedded data for another product", body: fmt.Sprintf(`<main><h1>Shirts</h1></main><script>self.__next_f.push(%s)</script>`, payload), exclude: []string{"Care evidence:", "Materials evidence:"}},
		{name: "recommendation marked by class", body: `<main><h1>Trousers</h1><div class="product-recommendations"><details><summary>Care</summary><p>Dry clean only</p></details></div><details><summary>Care</summary><p>Dry flat</p></details></main>`, want: []string{"Care evidence:\nDry flat"}},
		{name: "empty panels and other items", body: `<main><section><button aria-controls="care">Care</button><div id="care" hidden></div></section><aside><details><summary>Care</summary><p>Dry clean only</p></details></aside></main>`, exclude: []string{"Care evidence:", "Dry clean only"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := `<title>Trousers</title><nav>` + strings.Repeat("navigation ", 500) + `</nav>` + tt.body
			got, err := NewClient(NewClientInput{}).ParsePage("https://example.com/products/trousers", raw)
			require.NoError(t, err)

			for _, want := range tt.want {
				require.Contains(t, got.Text, want)
			}
			for _, not := range tt.exclude {
				require.NotContains(t, got.Text, not)
			}
		})
	}
}
