package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitColourOverrideHandler(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	pair := service.ColourOverride{A: "Black", B: "Navy", Verdict: "fine", Default: outfitformula.LevelOK}

	tests := []struct {
		name         string
		method       string
		target       string
		body         string
		setupMock    func(*mocks.MockColourOverrideService)
		wantStatus   int
		wantRetarget string
		wantInBody   []string
		wantNotBody  []string
	}{
		{
			name:   "list renders pairs and form",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().List(mock.Anything).Return([]service.ColourOverride{pair}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="colour-pairs-settings"`, "Black + Navy", "Built-in: OK", "bg-secondary text-ink", `hx-delete="/settings/colour-pairs?a=Black&amp;b=Navy"`,
				`name="swatch_a"`, `name="swatch_b"`, `value="Light blue"`, `name="verdict"`, `id="colour-pairs-value" class="text-muted-foreground text-sm" hx-swap-oob="true"`, "1 custom pair",
			},
			wantNotBody: []string{"toast"},
		},
		{
			name:   "list renders the effective matrix with override markers",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().List(mock.Anything).Return([]service.ColourOverride{pair}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="colour-matrix" x-show="matrixOpen" x-cloak`, "Show full matrix", "Your override",
				`data-pair="Navy+Black" data-level="good" data-override="true" title="Navy + Black: Good. Your override (built-in: OK)"`,
				`data-pair="Black+Navy" data-level="good" data-override="true"`,
				`data-pair="Green+Red" data-level="clash" title="Green + Red: Clash"`,
				`data-pair="Black+Brown" data-level="ok" title="Black + Brown: OK"`,
				"bg-secondary ring-ink ring-2 ring-inset", "sticky left-0",
			},
			wantNotBody: []string{`data-pair="Green+Red" data-level="clash" data-override`},
		},
		{
			name:   "list empty state",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().List(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No custom pairs. The built-in rules apply.", "Built-in rules"},
		},
		{
			name:   "clash chip",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().List(mock.Anything).Return([]service.ColourOverride{{A: "Light blue", B: "Red", Verdict: "clash", Default: outfitformula.LevelOK}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"bg-accent text-ink", "Light blue + Red", `a=Light+blue&amp;b=Red`},
		},
		{
			name:   "list error",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().List(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load colour pairs"},
		},
		{
			name:   "post saves and re-renders",
			method: http.MethodPost,
			body:   `{"swatch_a":"Navy","swatch_b":"Black","verdict":"fine"}`,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().Set(mock.Anything, service.SetColourOverrideInput{UserID: userID, A: "Navy", B: "Black", Verdict: "fine"}).Return(pair, nil)
				svc.EXPECT().List(mock.Anything).Return([]service.ColourOverride{pair}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Black + Navy", "Colour pair saved", "1 custom pair", `hx-swap-oob="true"`},
		},
		{
			name:   "post same swatch allowed",
			method: http.MethodPost,
			body:   `{"swatch_a":"Green","swatch_b":"Green","verdict":"fine"}`,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().Set(mock.Anything, service.SetColourOverrideInput{UserID: userID, A: "Green", B: "Green", Verdict: "fine"}).Return(pair, nil)
				svc.EXPECT().List(mock.Anything).Return([]service.ColourOverride{pair}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Colour pair saved"},
		},
		{
			name:         "post unknown swatch",
			method:       http.MethodPost,
			body:         `{"swatch_a":"Teal","swatch_b":"Black","verdict":"fine"}`,
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#colour-pair-errors",
			wantInBody:   []string{`role="alert"`, "Invalid value for swatch_a."},
		},
		{
			name:         "post bad verdict",
			method:       http.MethodPost,
			body:         `{"swatch_a":"Navy","swatch_b":"Black","verdict":"meh"}`,
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#colour-pair-errors",
			wantInBody:   []string{"Invalid value for verdict."},
		},
		{
			name:         "post missing fields",
			method:       http.MethodPost,
			body:         `{}`,
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#colour-pair-errors",
			wantInBody:   []string{"Invalid value for swatch_a.", "Invalid value for swatch_b.", "Invalid value for verdict."},
		},
		{
			name:         "post two patterns",
			method:       http.MethodPost,
			body:         `{"swatch_a":"Pattern","swatch_b":"Stripes","verdict":"fine"}`,
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#colour-pair-errors",
			wantInBody:   []string{"Two patterns are handled by the pattern rule."},
		},
		{
			name:   "post service rejects pair",
			method: http.MethodPost,
			body:   `{"swatch_a":"Navy","swatch_b":"Black","verdict":"fine"}`,
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().Set(mock.Anything, mock.Anything).Return(service.ColourOverride{}, service.ErrInvalidSwatchPair)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Invalid colour pair"},
		},
		{name: "post bad json", method: http.MethodPost, body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{
			name:   "delete removes and re-renders",
			method: http.MethodDelete,
			target: "/settings/colour-pairs?a=Light+blue&b=Red",
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().Remove(mock.Anything, "Light blue", "Red").Return(nil)
				svc.EXPECT().List(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Colour pair removed", "No custom pairs.", "Built-in rules"},
		},
		{
			name:   "delete store error",
			method: http.MethodDelete,
			target: "/settings/colour-pairs?a=Navy&b=Black",
			setupMock: func(svc *mocks.MockColourOverrideService) {
				svc.EXPECT().Remove(mock.Anything, "Navy", "Black").Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save colour pair"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockColourOverrideService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewColourOverrideHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, httptransport.NewRequestValidator())
			target := tt.target
			if target == "" {
				target = "/settings/colour-pairs"
			}
			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, target, body, userID)
			w := httptest.NewRecorder()

			switch tt.method {
			case http.MethodGet:
				handler.List(w, req)
			case http.MethodPost:
				handler.Set(w, req)
			case http.MethodDelete:
				handler.Remove(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
