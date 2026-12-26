package handlers_test

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitWishlistPhotoUpload(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	listing := uuid.Must(uuid.FromString("edc28361-9543-429b-b782-386b64b6179f"))
	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	truncated := photo.Bytes()[:41]
	avifPhoto, err := os.ReadFile("testdata/avif-named.jpg")
	require.NoError(t, err)

	for _, tt := range []struct {
		name                   string
		data                   []byte
		wantType               string
		create, listing, saved bool
		status                 int
	}{
		{name: "avif saved as .jpg on upload", data: avifPhoto, wantType: "image/jpeg", saved: true, status: http.StatusSeeOther},
		{name: "first reference photo", data: photo.Bytes(), create: true, saved: true, status: http.StatusSeeOther},
		{name: "listing photo", data: photo.Bytes(), listing: true, saved: true, status: http.StatusSeeOther},
		{name: "no photo on create", create: true, saved: true, status: http.StatusSeeOther},
		{name: "bad photo on create", data: []byte("not a photo"), create: true, status: http.StatusBadRequest},
		{name: "bad photo on upload", data: []byte("not a photo"), status: http.StatusBadRequest},
		{name: "truncated PNG on create", data: truncated, create: true, status: http.StatusBadRequest},
		{name: "truncated PNG on upload", data: truncated, status: http.StatusBadRequest},
		{name: "missing photo on upload", status: http.StatusBadRequest},
		{name: "oversize", data: make([]byte, 16<<20), status: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			r := wishlistPhotoRequest(t, tt.data)
			r.SetPathValue("id", id.String())
			var linkID *uuid.UUID
			if tt.listing {
				r.SetPathValue("linkID", listing.String())
				linkID = &listing
			}

			if tt.saved {
				var image *service.WantLinkImage
				if tt.data != nil {
					image = &service.WantLinkImage{Data: tt.data, ContentType: "image/png"}
				}
				switch {
				case tt.wantType != "":
					store.EXPECT().AddWantPhoto(t.Context(), mock.MatchedBy(func(in service.AddWantPhotoInput) bool {
						return in.WantID == id && in.Image.ContentType == tt.wantType && http.DetectContentType(in.Image.Data) == tt.wantType
					})).Return(uuid.Nil, nil).Once()
				case tt.create:
					store.EXPECT().CreateWant(t.Context(), service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", Photo: image}).Return(service.Want{ID: id}, nil).Once()
				default:
					store.EXPECT().AddWantPhoto(t.Context(), service.AddWantPhotoInput{WantID: id, LinkID: linkID, Image: *image}).Return(uuid.Nil, nil).Once()
				}
			}

			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			w := httptest.NewRecorder()
			if tt.create {
				h.Create(w, r)
			} else {
				h.UploadPhoto(w, r)
			}

			require.Equal(t, tt.status, w.Code)
			if tt.saved {
				require.Equal(t, "/wishlist/"+id.String(), w.Header().Get("Location"))
			}
		})
	}
}

func TestUnitWishlistPhotoUploadOnChange(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	photoID := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))
	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	store := mocks.NewMockWishlistStore(t)
	store.EXPECT().AddWantPhoto(t.Context(), mock.MatchedBy(func(in service.AddWantPhotoInput) bool {
		return in.WantID == id && in.LinkID == nil
	})).Return(photoID, nil).Once()
	store.EXPECT().GetWant(t.Context(), id).Return(service.Want{ID: id, Kind: service.WantStyle, Name: "Olive overshirt", PhotoIDs: []uuid.UUID{photoID}}, nil).Once()
	h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
	r := wishlistPhotoRequest(t, photo.Bytes())
	r.Header.Set("HX-Request", "true")
	r.SetPathValue("id", id.String())
	w := httptest.NewRecorder()

	h.UploadPhoto(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	require.True(t, strings.HasPrefix(strings.TrimSpace(w.Body.String()), "<article"))
	require.Contains(t, w.Body.String(), "/wishlist/"+id.String()+"/photos/"+photoID.String())
	require.Contains(t, w.Body.String(), `hx-trigger="change"`)
}

func TestUnitWishlistPhotoAccess(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	photoID := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))

	for _, tt := range []struct {
		name   string
		pathID string
		err    error
		status int
	}{
		{"found", photoID.String(), nil, http.StatusOK},
		{"not owned", photoID.String(), service.ErrNotFound, http.StatusNotFound},
		{"bad ID", "bad", nil, http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.pathID != "bad" {
				store.EXPECT().GetWantPhoto(t.Context(), service.WantPhotoKey{WantID: id, PhotoID: photoID}).
					Return(service.WantLinkImage{Data: []byte("photo bytes"), ContentType: "image/png"}, tt.err).Once()
			}

			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/wishlist/photo", nil)
			r.SetPathValue("id", id.String())
			r.SetPathValue("photoID", tt.pathID)
			w := httptest.NewRecorder()
			h.Photo(w, r)

			require.Equal(t, tt.status, w.Code)
			if tt.status == http.StatusOK {
				require.Equal(t, "image/png", w.Header().Get("Content-Type"))
				require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
				require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
				require.Equal(t, "photo bytes", w.Body.String())
			}
		})
	}
}

func TestUnitWishlistPhotoRemoval(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	photoID := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))
	removePath := "/wishlist/" + id.String() + "/photos/" + photoID.String() + "/remove"

	for _, tt := range []struct {
		name, body string
		htmx       bool
		removed    bool
		status     int
	}{
		{name: "plain form asks first", status: http.StatusOK},
		{name: "plain form confirmed", body: "confirm=yes", removed: true, status: http.StatusSeeOther},
		{name: "HTMX confirmed in browser", htmx: true, removed: true, status: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.removed {
				store.EXPECT().RemoveWantPhoto(t.Context(), service.WantPhotoKey{WantID: id, PhotoID: photoID}).Return(nil).Once()
			}
			if tt.htmx {
				store.EXPECT().GetWant(t.Context(), id).Return(service.Want{ID: id, Kind: service.WantStyle, Name: "Boots"}, nil).Once()
			}

			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, removePath, strings.NewReader(tt.body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tt.htmx {
				r.Header.Set("HX-Request", "true")
			}
			r.SetPathValue("id", id.String())
			r.SetPathValue("photoID", photoID.String())
			w := httptest.NewRecorder()

			h.RemovePhoto(w, r)

			require.Equal(t, tt.status, w.Code)
			if !tt.removed {
				require.Contains(t, w.Body.String(), "Remove this photo?")
				require.Contains(t, w.Body.String(), `name="confirm" value="yes"`)
				require.Contains(t, w.Body.String(), `action="`+removePath+`"`)
			}
		})
	}
}

func wishlistPhotoRequest(t *testing.T, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("kind", "style"))
	require.NoError(t, writer.WriteField("name", "Boots"))
	if data != nil {
		part, err := writer.CreateFormFile("image", "boots.png")
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	return r
}
