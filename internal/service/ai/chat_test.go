package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitParseChatMarkers(t *testing.T) {
	t.Parallel()

	id1 := uuid.Must(uuid.NewV7())
	id2 := uuid.Must(uuid.NewV7())

	prose := func(text string) ChatEvent { return ChatEvent{Kind: ChatEventProse, Text: text} }
	outfit := func(ids ...uuid.UUID) ChatEvent { return ChatEvent{Kind: ChatEventOutfit, ItemIDs: ids} }

	tests := []struct {
		name   string
		inputs []string
		want   []ChatEvent
	}{
		{
			name:   "plain prose",
			inputs: []string{"Hello, what should I wear?"},
			want:   []ChatEvent{prose("Hello, what should I wear?")},
		},
		{
			name:   "marker between prose",
			inputs: []string{"Try ", "[[outfit: " + id1.String() + "," + id2.String() + "]]", " for tomorrow."},
			want:   []ChatEvent{prose("Try "), outfit(id1, id2), prose(" for tomorrow.")},
		},
		{
			name:   "marker split across writes",
			inputs: []string{"Suggest [[outf", "it: " + id1.String() + "," + id2.String() + "]] please"},
			want:   []ChatEvent{prose("Suggest "), outfit(id1, id2), prose(" please")},
		},
		{
			name:   "two adjacent markers",
			inputs: []string{"[[outfit: " + id1.String() + "," + id2.String() + "]][[outfit: " + id2.String() + "," + id1.String() + "]]"},
			want:   []ChatEvent{outfit(id1, id2), outfit(id2, id1)},
		},
		{
			name:   "single item marker stays in the prose as a mention",
			inputs: []string{"Your **Tee** ", "[[" + id1.String() + "]]", " is free."},
			want:   []ChatEvent{prose("Your **Tee** "), prose("[[" + id1.String() + "]]"), prose(" is free.")},
		},
		{
			name:   "marker without the outfit prefix",
			inputs: []string{"Wear ", "[[" + id1.String() + ", " + id2.String() + "]]", " today."},
			want:   []ChatEvent{prose("Wear "), outfit(id1, id2), prose(" today.")},
		},
		{
			name:   "bare non-uuid brackets are prose",
			inputs: []string{"See [[notes]] here"},
			want:   []ChatEvent{prose("See "), prose("[[notes]]"), prose(" here")},
		},
		{
			name:   "malformed empty marker is prose",
			inputs: []string{"[[outfit:]]"},
			want:   []ChatEvent{prose("[[outfit:]]")},
		},
		{
			name:   "malformed non-uuid marker is prose",
			inputs: []string{"[[outfit: not-a-uuid]]"},
			want:   []ChatEvent{prose("[[outfit: not-a-uuid]]")},
		},
		{
			name:   "trailing partial marker is prose",
			inputs: []string{"[[outf"},
			want:   []ChatEvent{prose("[[outf")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := &markerParser{}
			var got []ChatEvent
			for _, in := range tt.inputs {
				got = append(got, p.Write(in)...)
			}
			got = append(got, p.Flush()...)

			require.Len(t, got, len(tt.want))
			for i := range tt.want {
				assert.Equal(t, tt.want[i].Kind, got[i].Kind)
				assert.Equal(t, tt.want[i].Text, got[i].Text)
				assert.Equal(t, tt.want[i].ItemIDs, got[i].ItemIDs)
			}
		})
	}
}

func TestUnitStreamChat_StreamsProseAndMarker(t *testing.T) {
	t.Parallel()

	id1 := uuid.Must(uuid.NewV7())
	id2 := uuid.Must(uuid.NewV7())
	chunks := []string{
		"Try this: ",
		"[[outfit: " + id1.String() + "," + id2.String() + "]]",
		" for your interview.",
	}

	aiClient, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		for _, c := range chunks {
			payload, _ := json.Marshal(map[string]any{
				"id":     "chatcmpl-test",
				"object": "chat.completion.chunk",
				"model":  "test",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]string{"content": c},
				}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	})

	stream, err := aiClient.StreamChat(t.Context(), ChatInput{Message: "what should I wear tomorrow"})
	require.NoError(t, err)

	var got []ChatEvent
	for ev := range stream.Events {
		got = append(got, ev)
	}

	require.Len(t, got, 4)
	assert.Equal(t, ChatEventProse, got[0].Kind)
	assert.Equal(t, "Try this: ", got[0].Text)
	assert.Equal(t, ChatEventOutfit, got[1].Kind)
	assert.Equal(t, []uuid.UUID{id1, id2}, got[1].ItemIDs)
	assert.Equal(t, ChatEventProse, got[2].Kind)
	assert.Equal(t, " for your interview.", got[2].Text)
	assert.Equal(t, ChatEventDone, got[3].Kind)
}

func TestUnitChatMessages(t *testing.T) {
	t.Parallel()

	shirt := uuid.Must(uuid.NewV7())
	jeans := uuid.Must(uuid.NewV7())

	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}

	tests := []struct {
		name string
		in   ChatInput
		want []message
	}{
		{
			name: "no history sends system and the new message",
			in:   ChatInput{Message: "dress me"},
			want: []message{
				{Role: "system", Content: systemStylist},
				{Role: "user", Content: "USER MESSAGE: dress me\n"},
			},
		},
		{
			name: "history goes between the system prompt and the new message",
			in: ChatInput{
				Message: "something warmer?",
				History: []ChatMessage{
					{Role: ChatRoleUser, Content: "what for Thursday?"},
					{Role: ChatRoleAssistant, Content: "Try " + OutfitMarker([]uuid.UUID{shirt, jeans}) + " for the office."},
				},
			},
			want: []message{
				{Role: "system", Content: systemStylist},
				{Role: "user", Content: "what for Thursday?"},
				{Role: "assistant", Content: fmt.Sprintf("Try [[outfit: %s,%s]] for the office.", shirt, jeans)},
				{Role: "user", Content: "USER MESSAGE: something warmer?\n"},
			},
		},
		{
			name: "empty and unknown history entries are dropped",
			in: ChatInput{
				Message: "hi",
				History: []ChatMessage{
					{Role: ChatRoleAssistant, Content: ""},
					{Role: "tool", Content: "ignored"},
				},
			},
			want: []message{
				{Role: "system", Content: systemStylist},
				{Role: "user", Content: "USER MESSAGE: hi\n"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw, err := json.Marshal(chatMessages(tt.in))
			require.NoError(t, err)

			var got []message
			require.NoError(t, json.Unmarshal(raw, &got))
			assert.Equal(t, tt.want, got)
		})
	}
}
