package mcp_test

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
)

func TestUnitMCPItemPhotosValidation(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	png := base64.StdEncoding.EncodeToString(encodePNG(t))
	photo := fmt.Sprintf(`{"image_base64":%q}`, png)
	tooMany := strings.TrimSuffix(strings.Repeat(photo+",", service.MaxItemPhotos+1), ",")
	tooLarge := base64.StdEncoding.EncodeToString(padPNG(t, 4<<20+1))
	fourMiB := base64.StdEncoding.EncodeToString(padPNG(t, 4<<20))
	avif, err := os.ReadFile("../http/handlers/testdata/avif-named.jpg")
	require.NoError(t, err)
	brokenAVIF := base64.StdEncoding.EncodeToString(avif[:200])

	tests := []struct {
		name      string
		tool      string
		photos    string
		wantError string
	}{
		{name: "both sources", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q,"url":"https://shop.example.com/a.jpg"}]`, png), wantError: "exactly one of image_base64 or url"},
		{name: "neither source", tool: "create_item", photos: `[{"keep_background":true}]`, wantError: "exactly one of image_base64 or url"},
		{name: "too many photos", tool: "create_item", photos: fmt.Sprintf(`[%s]`, tooMany), wantError: "invalid input: too many photos: send at most 8 per call"},
		{name: "bad base64", tool: "create_item", photos: `[{"image_base64":"not base64!"}]`, wantError: "invalid input: photos[0]: image_base64 is not valid base64"},
		{name: "unsupported type", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q}]`, base64.StdEncoding.EncodeToString([]byte("hello"))), wantError: "unsupported image type"},
		{name: "too large", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q}]`, tooLarge), wantError: "invalid input: photos[0]: photo too large: image_base64 photos must be at most 4 MiB decoded; use url for larger images"},
		{name: "too large in total", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q},{"image_base64":%q},{"image_base64":%q}]`, fourMiB, fourMiB, png), wantError: "invalid input: photos too large in total: send at most 8 MiB of image_base64 per call; use url for larger images"},
		{name: "broken avif", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q}]`, brokenAVIF), wantError: "invalid input: photos[0]: photo could not be read"},
		{name: "two covers", tool: "create_item", photos: fmt.Sprintf(`[{"image_base64":%q,"make_cover":true},{"url":"https://shop.example.com/a.jpg","make_cover":true}]`, png), wantError: "only one photo can set make_cover"},
		{name: "url must be http", tool: "create_item", photos: `[{"url":"file:///etc/passwd"}]`, wantError: "photos[0].url must be an http or https link"},
		{name: "update validates before saving", tool: "update_item", photos: `[{}]`, wantError: "exactly one of image_base64 or url"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: uuid.Must(uuid.NewV7())}, nil)
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
			args := fmt.Sprintf(`{"name":"Grey socks","category":"Accessories","photos":%s}`, tt.photos)
			if tt.tool == "update_item" {
				args = fmt.Sprintf(`{"id":%q,"photos":%s}`, itemID, tt.photos)
			}

			result := env.callTool(t, token, tt.tool, args)

			require.True(t, result.IsError, "expected tool error")
			assert.Contains(t, textOf(result), tt.wantError)
		})
	}
}

func TestUnitMCPRequestSizeLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		size       int
		wantStatus int
	}{
		{name: "over 12 MiB is refused", size: 12<<20 + 1, wantStatus: http.StatusRequestEntityTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: uuid.Must(uuid.NewV7())}, nil).Maybe()
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"pad":%q}}`, strings.Repeat("a", tt.size))

			resp := env.post(t, token, body)

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
		})
	}
}

func TestUnitMCPCreateItemPhotos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	uploadIDs := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	png := encodePNG(t)
	b64 := base64.StdEncoding.EncodeToString(png)
	large := padPNG(t, 4<<20)
	huge := gothreadstest.PNGHeader(30000, 30000)
	avif, err := os.ReadFile("../http/handlers/testdata/avif-named.jpg")
	require.NoError(t, err)
	avifAsJPEG, err := imageprocessing.NormalizeUpload(avif)
	require.NoError(t, err)
	const photoURL = "https://shop.example.com/socks.jpg"
	processing := func(i int) string {
		return fmt.Sprintf(`{"status":"processing","upload_id":%q}`, uploadIDs[i])
	}

	type fetch struct {
		data []byte
		err  error
	}
	type add struct {
		in     service.AddItemPhotoInput
		status service.ItemUploadStatus
		errMsg string
		err    error
	}
	tests := []struct {
		name     string
		photos   string
		fetches  []fetch
		adds     []add
		wantJSON []string
	}{
		{
			name:     "base64 photo is queued with keep_background",
			photos:   fmt.Sprintf(`[{"image_base64":%q,"keep_background":true}]`, b64),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png, KeepBackground: true}}},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[%s]`, processing(0))},
		},
		{
			name:     "data url prefix with whitespace is accepted",
			photos:   fmt.Sprintf(`[{"image_base64":"data:image/png;base64, %s\n"}]`, b64),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}}},
			wantJSON: []string{processing(0)},
		},
		{
			name:     "avif photo is converted before it is queued",
			photos:   fmt.Sprintf(`[{"image_base64":%q}]`, base64.StdEncoding.EncodeToString(avif)),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: avifAsJPEG}}},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[%s]`, processing(0))},
		},
		{
			name:     "url photo is fetched then queued under its file name",
			photos:   fmt.Sprintf(`[{"url":%q}]`, photoURL),
			fetches:  []fetch{{data: png}},
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "socks.jpg", ImageData: png}}},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[%s]`, processing(0))},
		},
		{
			name:   "make_cover is passed to the service",
			photos: fmt.Sprintf(`[{"image_base64":%q},{"image_base64":%q,"make_cover":true}]`, b64, b64),
			adds: []add{
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}},
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-2", ImageData: png, MakeCover: true}},
			},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[%s,%s]`, processing(0), processing(1))},
		},
		{
			name:   "8 MiB of inline photos fit in one call",
			photos: fmt.Sprintf(`[{"image_base64":%q},{"image_base64":%q}]`, base64.StdEncoding.EncodeToString(large), base64.StdEncoding.EncodeToString(large)),
			adds: []add{
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: large}},
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-2", ImageData: large}},
			},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[%s,%s]`, processing(0), processing(1))},
		},
		{
			name:     "an upload that failed to queue keeps its id and message",
			photos:   fmt.Sprintf(`[{"image_base64":%q}]`, b64),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}, status: service.ItemUploadStatusFailed, errMsg: "Couldn't save that photo."}},
			wantJSON: []string{fmt.Sprintf(`"photo_uploads":[{"error":"Couldn't save that photo.","status":"failed","upload_id":%q}]`, uploadIDs[0])},
		},
		{
			name:     "a photo over the pixel limit is reported as too large",
			photos:   fmt.Sprintf(`[{"image_base64":%q}]`, base64.StdEncoding.EncodeToString(huge)),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: huge}, err: fmt.Errorf("failed to check item photo: %w", imageprocessing.ErrTooManyPixels)}},
			wantJSON: []string{`"photo_uploads":[{"error":"photo too large: at most 20 megapixels","status":"failed"}]`},
		},
		{
			name:     "an unreadable photo asks for a complete image",
			photos:   fmt.Sprintf(`[{"image_base64":%q}]`, b64),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}, err: fmt.Errorf("failed to check item photo: %w", imageprocessing.ErrUnreadable)}},
			wantJSON: []string{`"photo_uploads":[{"error":"photo could not be read: send a complete JPEG, PNG, WebP or AVIF","status":"failed"}]`},
		},
		{
			name:     "an unknown dispatch outcome says to check before resending",
			photos:   fmt.Sprintf(`[{"image_base64":%q}]`, b64),
			adds:     []add{{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}, err: service.ErrJobDispatchCommitUnknown}},
			wantJSON: []string{`"photo_uploads":[{"error":"photo may have been queued: check get_item before sending it again","status":"failed"}]`},
		},
		{
			name:     "a url photo over the fetch limit is reported as too large",
			photos:   fmt.Sprintf(`[{"url":%q}]`, photoURL),
			fetches:  []fetch{{err: fmt.Errorf("failed to fetch product image: %w: %w", service.ErrProductPageUnavailable, service.ErrProductImageTooLarge)}},
			wantJSON: []string{`"photo_uploads":[{"error":"photo too large: url images must be at most 10 MiB","status":"failed"}]`},
		},
		{
			name:   "fetch failures say why",
			photos: fmt.Sprintf(`[{"url":%q},{"url":%q},{"url":%q}]`, photoURL, photoURL, photoURL),
			fetches: []fetch{
				{err: fmt.Errorf("failed to fetch product image: %w: %w: %w", service.ErrProductPageUnavailable, service.ErrProductPageNotFound, service.HTTPStatusError(404))},
				{err: fmt.Errorf("failed to fetch product image: %w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout)},
				{err: service.ErrInvalidProductURL},
			},
			wantJSON: []string{
				`{"error":"failed to fetch photo: url returned HTTP 404","status":"failed"}`,
				`{"error":"failed to fetch photo: url timed out","status":"failed"}`,
				`{"error":"failed to fetch photo: url must be an http or https link","status":"failed"}`,
			},
		},
		{
			name:    "failed photos are reported and the item is kept",
			photos:  fmt.Sprintf(`[{"image_base64":%q},{"url":%q},{"url":%q},{"image_base64":%q},{"image_base64":%q}]`, b64, photoURL, photoURL, b64, b64),
			fetches: []fetch{{err: service.ErrProductPageUnavailable}, {data: []byte("<html>not an image</html>")}},
			adds: []add{
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-1", ImageData: png}},
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-4", ImageData: png}, err: service.ErrItemPhotoLimit},
				{in: service.AddItemPhotoInput{Filename: "mcp-photo-5", ImageData: png}, err: assert.AnError},
			},
			wantJSON: []string{fmt.Sprintf(
				`"photo_uploads":[%s,{"error":"failed to fetch photo: check the url is a public image link","status":"failed"},`+
					`{"error":"unsupported image type: send a JPEG, PNG, WebP or AVIF","status":"failed"},`+
					`{"error":"item photo limit reached: an item holds at most %d photos besides its cover, counting photos still processing","status":"failed"},`+
					`{"error":"failed to queue photo","status":"failed"}]`,
				processing(0), service.MaxItemPhotos,
			)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			created := service.Item{ID: itemID, Name: "Grey socks", Category: "Accessories"}
			env.items.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{Name: "Grey socks", Category: "Accessories"}).Return(created, nil).Once()
			env.items.EXPECT().GetItem(mock.Anything, itemID).Return(created, nil)
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil).Maybe()
			for _, f := range tt.fetches {
				env.images.EXPECT().FetchImage(mock.Anything, photoURL).Return(f.data, "image/png", f.err).Once()
			}
			for i, a := range tt.adds {
				a.in.UserID, a.in.ItemID = userID, itemID
				status := cmp.Or(a.status, service.ItemUploadStatusQueued)
				upload := service.ItemUpload{ID: uploadIDs[min(i, len(uploadIDs)-1)], Kind: service.ItemPhotoJobKind, Status: status, ErrorMessage: a.errMsg}
				if a.err != nil {
					upload = service.ItemUpload{}
				}
				env.items.EXPECT().AddItemPhoto(mock.Anything, a.in).Return(upload, a.err).Once()
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

			result := env.callTool(t, token, "create_item", fmt.Sprintf(`{"name":"Grey socks","category":"Accessories","photos":%s}`, tt.photos))

			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			assert.Contains(t, string(raw), `"name":"Grey socks"`)
			for _, want := range tt.wantJSON {
				assert.Contains(t, string(raw), want)
			}
		})
	}
}

func TestUnitMCPUpdateItemPhotos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	uploadID := uuid.Must(uuid.NewV7())
	png := encodePNG(t)
	b64 := base64.StdEncoding.EncodeToString(png)
	current := fullItem(itemID)

	tests := []struct {
		name       string
		args       string
		wantUpdate bool
		getErr     error
		wantError  string
	}{
		{
			name: "photos alone append without saving fields",
			args: fmt.Sprintf(`{"id":%q,"photos":[{"image_base64":%q,"make_cover":true}]}`, itemID, b64),
		},
		{
			name:       "fields and photos together",
			args:       fmt.Sprintf(`{"id":%q,"name":"Blue Oxford shirt","photos":[{"image_base64":%q,"make_cover":true}]}`, itemID, b64),
			wantUpdate: true,
		},
		{
			name:      "missing item queues nothing",
			args:      fmt.Sprintf(`{"id":%q,"photos":[{"image_base64":%q,"make_cover":true}]}`, itemID, b64),
			getErr:    service.ErrItemNotFound,
			wantError: "item not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			env.items.EXPECT().GetItem(mock.Anything, itemID).Return(current, tt.getErr)
			env.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil).Maybe()
			if tt.wantUpdate {
				env.items.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
					return in.Name == "Blue Oxford shirt"
				})).Return(current, nil).Once()
			}
			if tt.getErr == nil {
				env.items.EXPECT().AddItemPhoto(mock.Anything, service.AddItemPhotoInput{UserID: userID, ItemID: itemID, Filename: "mcp-photo-1", ImageData: png, MakeCover: true}).
					Return(service.ItemUpload{ID: uploadID, Kind: service.ItemPhotoJobKind, Status: service.ItemUploadStatusQueued}, nil).Once()
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

			result := env.callTool(t, token, "update_item", tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			assert.Contains(t, string(raw), fmt.Sprintf(`"photo_uploads":[{"status":"processing","upload_id":%q}]`, uploadID))
		})
	}
}

func TestUnitMCPGetPhotoUpload(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	photo := func(p service.ItemUploadPhoto) *service.ItemUploadPhoto {
		p.ItemID = itemID
		return &p
	}

	tests := []struct {
		name      string
		args      string
		upload    service.ItemUpload
		getErr    error
		noCall    bool
		wantJSON  string
		wantError string
	}{
		{
			name:     "queued photo is processing",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusQueued, Photo: photo(service.ItemUploadPhoto{})},
			wantJSON: fmt.Sprintf(`{"id":%q,"item_id":%q,"status":"processing"}`, jobID, itemID),
		},
		{
			name:     "retrying photo is still processing",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusRetrying, Photo: photo(service.ItemUploadPhoto{})},
			wantJSON: fmt.Sprintf(`{"id":%q,"item_id":%q,"status":"processing"}`, jobID, itemID),
		},
		{
			name:     "done photo that became the cover",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusCompleted, Photo: photo(service.ItemUploadPhoto{PhotoURL: "/images/a.png", Cover: true})},
			wantJSON: fmt.Sprintf(`{"cover":true,"id":%q,"item_id":%q,"photo_url":"/images/a.png","status":"done"}`, jobID, itemID),
		},
		{
			name:     "done photo that kept its background on request",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusCompleted, Photo: photo(service.ItemUploadPhoto{PhotoURL: "/images/a.jpg", KeepBackground: true})},
			wantJSON: fmt.Sprintf(`{"background_kept":true,"id":%q,"item_id":%q,"photo_url":"/images/a.jpg","status":"done"}`, jobID, itemID),
		},
		{
			name:     "done photo whose background removal failed",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusCompleted, Photo: photo(service.ItemUploadPhoto{PhotoURL: "/images/a.jpg", BackgroundKept: true})},
			wantJSON: fmt.Sprintf(`{"background_kept":true,"id":%q,"item_id":%q,"photo_url":"/images/a.jpg","status":"done"}`, jobID, itemID),
		},
		{
			name:     "failed photo carries its message",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusFailed, ErrorMessage: "This item already has the maximum number of photos.", Photo: photo(service.ItemUploadPhoto{})},
			wantJSON: fmt.Sprintf(`{"error":"This item already has the maximum number of photos.","id":%q,"item_id":%q,"status":"failed"}`, jobID, itemID),
		},
		{
			name:     "a job waiting for an operator is reported as failed",
			upload:   service.ItemUpload{Status: service.ItemUploadStatusProcessing, NeedsOperator: true, Photo: photo(service.ItemUploadPhoto{})},
			wantJSON: fmt.Sprintf(`{"error":"photo processing stalled: check get_item before sending it again","id":%q,"item_id":%q,"status":"failed"}`, jobID, itemID),
		},
		{
			name:      "an import job is not a photo upload",
			upload:    service.ItemUpload{Kind: service.ItemImportLinkJobKind, Status: service.ItemUploadStatusCompleted},
			wantError: "not found",
		},
		{
			name:      "another user's job is not found",
			getErr:    fmt.Errorf("failed to get item upload: %w", service.ErrNotFound),
			wantError: "not found",
		},
		{
			name:      "a bad id is refused",
			args:      `{"id":"nope"}`,
			noCall:    true,
			wantError: "is not a valid id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if !tt.noCall {
				upload := tt.upload
				upload.ID = jobID
				upload.Kind = cmp.Or(upload.Kind, service.ItemPhotoJobKind)
				env.items.EXPECT().GetItemUpload(mock.Anything, userID, jobID).Return(upload, tt.getErr).Once()
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})
			args := cmp.Or(tt.args, fmt.Sprintf(`{"id":%q}`, jobID))

			result := env.callTool(t, token, "get_photo_upload", args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantJSON, string(raw))
		})
	}
}

func padPNG(t *testing.T, size int) []byte {
	t.Helper()
	png := encodePNG(t)
	return append(png, make([]byte, size-len(png))...)
}
