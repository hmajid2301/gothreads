package ai

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/carelabel"
)

func TestUnitReadCareIcons(t *testing.T) {
	t.Parallel()

	thirty := 30
	tests := []struct {
		name      string
		in        CareIconsInput
		reply     string
		wantModel string
		wantBody  []string
		want      []carelabel.Instruction
		wantErr   error
	}{
		{
			name:      "reads the care notes with the text model",
			in:        CareIconsInput{Item: CareItem{Name: "Merino Crew"}, Notes: "Machine wash at max 30°C\nDo not tumble dry"},
			reply:     `{"care_instructions":[{"kind":"machine_wash","text":"Machine wash at max 30°C","max_temp_c":30},{"kind":"do_not_tumble_dry","text":"Do not tumble dry"}]}`,
			wantModel: "test-text",
			wantBody:  []string{"Merino Crew", "Machine wash at max 30°C", "leather_specialist", "transcribe garment care labels"},
			want: []carelabel.Instruction{
				{Kind: carelabel.MachineWash, Text: "Machine wash at max 30°C", MaxTempC: &thirty},
				{Kind: carelabel.DoNotTumbleDry, Text: "Do not tumble dry"},
			},
		},
		{
			name:      "reads a label photo with the vision model",
			in:        CareIconsInput{Item: CareItem{Name: "Merino Crew"}, Photo: &RatingPhoto{Label: "Selected care label photo", ContentType: "image/png", Base64: "YQ=="}},
			reply:     `{"care_instructions":[{"kind":"hand_wash","text":"Hand wash"}]}`,
			wantModel: "test-vision",
			wantBody:  []string{"Selected care label photo", "data:image/png;base64,YQ=="},
			want:      []carelabel.Instruction{{Kind: carelabel.HandWash, Text: "Hand wash"}},
		},
		{
			name:      "drops a temperature the wording does not state",
			in:        CareIconsInput{Notes: "Machine wash"},
			reply:     `{"care_instructions":[{"kind":"machine_wash","text":"Machine wash","max_temp_c":40}]}`,
			wantModel: "test-text",
			want:      []carelabel.Instruction{{Kind: carelabel.MachineWash, Text: "Machine wash"}},
		},
		{
			name:      "nothing readable",
			in:        CareIconsInput{Notes: "Lovely jumper"},
			reply:     `{"care_instructions":[]}`,
			wantModel: "test-text",
			wantErr:   ErrNoCareInstructions,
		},
		{
			name:      "not json",
			in:        CareIconsInput{Notes: "Hand wash"},
			reply:     "hand wash it",
			wantModel: "test-text",
			wantErr:   ErrUnparsableResponse,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, _ := newTestAIClient(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Contains(t, string(body), `"model":"`+tt.wantModel+`"`)
				for _, s := range tt.wantBody {
					assert.Contains(t, string(body), s)
				}
				encodeChatResponse(t, w, tt.reply)
			})

			got, err := client.ReadCareIcons(t.Context(), tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
