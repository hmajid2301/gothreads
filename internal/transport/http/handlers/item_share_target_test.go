package handlers_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitShareTarget(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	longURL := fmt.Sprintf("https://shop.example/%s", strings.Repeat("a", 2048))
	longText := fmt.Sprintf("%s https://shop.example/chinos", strings.Repeat("é", 2100))

	tests := []struct {
		name         string
		form         shareForm
		contentType  string
		fetchSite    string
		origin       string
		bodyLimit    int64
		setupMock    func(*mocks.MockItemService)
		wantStatus   int
		wantLocation string
		wantFlash    flash.Message
		wantInBody   []string
	}{
		{
			name: "photo queues an upload and lands on the upload feed",
			form: shareForm{files: []shareFile{{name: "overshirt.png", data: testLargePNGBytes}}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, userID, mock.MatchedBy(func(in service.UploadAndAnalyzeManyInput) bool {
					return len(in.Files) == 1 && in.Files[0].Filename == "overshirt.png" && len(in.Files[0].ImageData) > 0 && !in.KeepBackground
				})).Return(service.UploadAndAnalyzeManyResult{}, nil)
			},
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new?shared=1",
			wantFlash:    flash.Message{Kind: flash.PhotosShared, N: 1},
		},
		{
			name: "several photos win over a shared link and say so",
			form: shareForm{
				fields: map[string]string{"url": "https://shop.example/oxford", "title": "Oxford shirt"},
				files:  []shareFile{{name: "a.png", data: testLargePNGBytes}, {name: "b.webp", data: testWebPBytes}},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, userID, mock.MatchedBy(func(in service.UploadAndAnalyzeManyInput) bool {
					return len(in.Files) == 2
				})).Return(service.UploadAndAnalyzeManyResult{}, nil)
			},
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new?shared=1",
			wantFlash:    flash.Message{Kind: flash.PhotosSharedNoLink, N: 2},
		},
		{
			name:         "link only opens the product import",
			form:         shareForm{fields: map[string]string{"url": "https://shop.example/oxford?colour=navy", "title": "Oxford shirt"}},
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new?url=https%3A%2F%2Fshop.example%2Foxford%3Fcolour%3Dnavy",
		},
		{
			name:         "text only is passed to the import",
			form:         shareForm{fields: map[string]string{"text": "Look at this https://shop.example/chinos"}},
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new?text=Look+at+this+https%3A%2F%2Fshop.example%2Fchinos",
		},
		{
			name:         "over-long text is truncated, not refused",
			form:         shareForm{fields: map[string]string{"text": longText}},
			wantStatus:   http.StatusSeeOther,
			wantLocation: fmt.Sprintf("/items/new?text=%s", url.QueryEscape(strings.Repeat("é", 2000))),
		},
		{
			name:       "nothing shared",
			form:       shareForm{fields: map[string]string{"title": "Hello"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Nothing to add", `href="/items/new"`},
		},
		{
			name:       "non-image file",
			form:       shareForm{files: []shareFile{{name: "notes.png", data: []byte("not a photo at all")}}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Only JPG, PNG or WebP allowed", `role="alert"`},
		},
		{
			name:       "oversize photo",
			form:       shareForm{files: []shareFile{{name: "huge.png", data: bytes.Repeat([]byte{0}, 15<<20+1)}}},
			wantStatus: http.StatusRequestEntityTooLarge,
			wantInBody: []string{"File larger than 15MB"},
		},
		{
			name:       "too many photos",
			form:       shareForm{files: repeatShareFile(11)},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Share up to 10 photos at a time"},
		},
		{
			name:       "whole share over the body cap",
			form:       shareForm{files: []shareFile{{name: "a.png", data: testLargePNGBytes}, {name: "b.png", data: testLargePNGBytes}}},
			bodyLimit:  int64(len(testLargePNGBytes)) + 512,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantInBody: []string{"That&#39;s too much to share at once."},
		},
		{
			name:       "link too long",
			form:       shareForm{fields: map[string]string{"url": longURL}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Use at most 2048 characters."},
		},
		{
			name:        "not multipart",
			form:        shareForm{fields: map[string]string{"url": "https://shop.example/oxford"}},
			contentType: "application/x-www-form-urlencoded",
			wantStatus:  http.StatusUnsupportedMediaType,
			wantInBody:  []string{"That share wasn&#39;t photos or a link."},
		},
		{
			name:       "cross-site post",
			form:       shareForm{files: []shareFile{{name: "overshirt.png", data: testLargePNGBytes}}},
			fetchSite:  "cross-site",
			wantStatus: http.StatusForbidden,
			wantInBody: []string{"That share came from another site."},
		},
		{
			name:       "same-site sibling post",
			form:       shareForm{files: []shareFile{{name: "overshirt.png", data: testLargePNGBytes}}},
			fetchSite:  "same-site",
			wantStatus: http.StatusForbidden,
			wantInBody: []string{"That share came from another site."},
		},
		{
			name:       "foreign origin without fetch metadata",
			form:       shareForm{files: []shareFile{{name: "overshirt.png", data: testLargePNGBytes}}},
			fetchSite:  "omit",
			origin:     "https://evil.example",
			wantStatus: http.StatusForbidden,
			wantInBody: []string{"That share came from another site."},
		},
		{
			name: "upload fails",
			form: shareForm{files: []shareFile{{name: "overshirt.png", data: testLargePNGBytes}}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, userID, mock.Anything).Return(service.UploadAndAnalyzeManyResult{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"add those photos. Try again"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.bodyLimit > 0 {
				handler.SetShareBodyLimit(tt.bodyLimit)
			}
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			body, contentType := tt.form.build(t)
			if tt.contentType != "" {
				contentType = tt.contentType
			}
			fetchSite := tt.fetchSite
			if fetchSite == "" {
				fetchSite = "none"
			}
			req := authedRequest(t, http.MethodPost, "/share-target", body, userID)
			req.Header.Set("Content-Type", contentType)
			if fetchSite != "omit" {
				req.Header.Set("Sec-Fetch-Site", fetchSite)
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			w := httptest.NewRecorder()

			handler.ShareTarget(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			assertShareFlash(t, w, tt.wantFlash)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

type shareFile struct {
	name string
	data []byte
}

type shareForm struct {
	fields map[string]string
	files  []shareFile
}

func (f shareForm) build(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for k, v := range f.fields {
		require.NoError(t, writer.WriteField(k, v))
	}
	for _, file := range f.files {
		part, err := writer.CreateFormFile("files", file.name)
		require.NoError(t, err)
		_, err = part.Write(file.data)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return &buf, writer.FormDataContentType()
}

func repeatShareFile(n int) []shareFile {
	files := make([]shareFile, n)
	for i := range files {
		files[i] = shareFile{name: fmt.Sprintf("tee-%d.png", i), data: testPNGBytes}
	}
	return files
}

func assertShareFlash(t *testing.T, w *httptest.ResponseRecorder, want flash.Message) {
	t.Helper()

	var found *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == flash.CookieName {
			found = c
		}
	}
	if want.Kind == "" {
		assert.Nil(t, found, "no flash cookie")
		return
	}
	require.NotNil(t, found, "flash cookie set")
	got, err := flash.Decode(found.Value)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}
