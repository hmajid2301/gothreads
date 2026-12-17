package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSanitizeCheckFit(t *testing.T) {
	t.Parallel()

	rules := []FitRuleInput{{Name: "Shoulders", Rule: "On the bone"}, {Name: "Room to layer", Rule: "Over a hoodie"}}
	poses := []string{"front", "arms_up"}
	half, out := 0.5, 1.4

	tests := []struct {
		name    string
		in      CheckFitResult
		want    CheckFitResult
		wantErr bool
	}{
		{name: "missing level", in: CheckFitResult{Verdict: "x"}, wantErr: true},
		{
			name: "clamps high level and trims text",
			in:   CheckFitResult{Level: 7, Verdict: strings.Repeat("v", 80), Tip: strings.Repeat("t", 200)},
			want: CheckFitResult{Level: 5, Verdict: strings.Repeat("v", 60), Tip: strings.Repeat("t", 160), Findings: []FitFindingResult{}},
		},
		{
			name: "drops unknown rule, pose and status; normalises",
			in: CheckFitResult{Level: 2, Verdict: " Too tight ", Findings: []FitFindingResult{
				{Rule: "shoulders", Status: "ok", Note: "Fine", Pose: "front", X: &half, Y: &out},
				{Rule: "Room to layer", Status: "issue", Direction: "Tight", Note: "Pulls", Pose: "arms_up"},
				{Rule: "Collar", Status: "ok", Pose: "front"},
				{Rule: "Shoulders", Status: "ok", Pose: "sitting"},
				{Rule: "Shoulders", Status: "great", Pose: "front"},
				{Rule: "Shoulders", Status: "watch", Direction: "baggy", Pose: "front"},
			}},
			want: CheckFitResult{Level: 2, Verdict: "Too tight", Findings: []FitFindingResult{
				{Rule: "Shoulders", Status: "ok", Note: "Fine", Pose: "front", X: &half},
				{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls", Pose: "arms_up"},
				{Rule: "Shoulders", Status: "watch", Pose: "front"},
			}},
		},
		{
			name: "direction dropped when ok",
			in:   CheckFitResult{Level: 4, Findings: []FitFindingResult{{Rule: "Shoulders", Status: "ok", Direction: "loose", Pose: "front"}}},
			want: CheckFitResult{Level: 4, Findings: []FitFindingResult{{Rule: "Shoulders", Status: "ok", Pose: "front"}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := sanitizeCheckFit(tt.in, rules, poses)
			if tt.wantErr {
				require.ErrorIs(t, err, ErrUnparsableResponse)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCheckFitRequest(t *testing.T) {
	t.Parallel()

	var body map[string]any
	client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &body))
		encodeChatResponse(t, w, `{"level":2,"verdict":"Too tight to layer","tip":"Size up","findings":[{"rule":"Room to layer","status":"issue","direction":"tight","note":"Tight across the back","pose":"back"},{"rule":"Nope","status":"ok","pose":"front"}]}`)
	})

	got, err := client.CheckFit(t.Context(), CheckFitInput{
		Category: "Outerwear",
		ItemName: "Rust Bomber Jacket",
		Size:     "M",
		Rules:    []FitRuleInput{{Name: "Room to layer", Rule: "Fits over a hoodie"}},
		Guides:   []string{"Put This On: shoulders on the bone"},
		Photos: []FitPhotoInput{
			{Pose: "front", Base64: "AAA", ContentType: "image/png"},
			{Pose: "back", Base64: "BBB", ContentType: "image/jpeg"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, CheckFitResult{Level: 2, Verdict: "Too tight to layer", Tip: "Size up", Findings: []FitFindingResult{
		{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Tight across the back", Pose: "back"},
	}}, got)

	assert.Equal(t, "test-vision", body["model"])
	messages := body["messages"].([]any)
	parts := messages[len(messages)-1].(map[string]any)["content"].([]any)
	var images []string
	var text string
	for _, p := range parts {
		part := p.(map[string]any)
		switch part["type"] {
		case "image_url":
			images = append(images, part["image_url"].(map[string]any)["url"].(string))
		case "text":
			text += part["text"].(string)
		}
	}
	assert.Equal(t, []string{"data:image/png;base64,AAA", "data:image/jpeg;base64,BBB"}, images)
	assert.Contains(t, text, "Room to layer: Fits over a hoodie")
	assert.Contains(t, text, "Photo 1: front")
	assert.Contains(t, text, "Photo 2: back")
	assert.Contains(t, text, "Put This On: shoulders on the bone")
	assert.Contains(t, text, "5 Fits perfectly")
}

func TestUnitSuggestFitRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		in        SuggestFitRulesInput
		wantModel string
	}{
		{name: "text guide uses text model", in: SuggestFitRulesInput{Category: "Outerwear", Text: "Shoulders should sit on the bone"}, wantModel: "test-text"},
		{name: "photo guide uses vision model", in: SuggestFitRulesInput{Category: "Outerwear", ImageBase64: "AAA", ContentType: "image/png"}, wantModel: "test-vision"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var model string
			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				model, _ = body["model"].(string)
				encodeChatResponse(t, w, `{"rules":[
					{"name":"shoulders","rule":"Dup"},
					{"name":"Length","rule":"Below the hip"},
					{"name":"","rule":"x"},
					{"name":"`+strings.Repeat("n", 33)+`","rule":"x"},
					{"name":"A","rule":"a"},{"name":"B","rule":"b"},{"name":"C","rule":"c"},{"name":"D","rule":"d"},{"name":"E","rule":"e"}]}`)
			})

			in := tt.in
			in.Existing = []FitRuleInput{{Name: "Shoulders", Rule: "On the bone"}}
			got, err := client.SuggestFitRules(t.Context(), in)
			require.NoError(t, err)
			assert.Equal(t, tt.wantModel, model)
			assert.Equal(t, []FitRuleSuggestion{{Name: "Length", Rule: "Below the hip"}, {Name: "A", Rule: "a"}, {Name: "B", Rule: "b"}, {Name: "C", Rule: "c"}, {Name: "D", Rule: "d"}}, got)
		})
	}
}
