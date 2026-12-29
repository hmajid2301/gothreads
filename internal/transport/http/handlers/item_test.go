package handlers_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

var testPNGBytes = func() []byte {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

var testWebPBytes = func() []byte {
	data, err := os.ReadFile("testdata/photo.webp")
	if err != nil {
		panic(err)
	}
	return data
}()

var testAVIFBytes = func() []byte {
	data, err := os.ReadFile("testdata/avif-named.jpg")
	if err != nil {
		panic(err)
	}
	return data
}()

var testLargePNGBytes = func() []byte {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

func setupMockTest(t *testing.T) (*handlers.ItemHandler, *mocks.MockItemService) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := mocks.NewMockItemService(t)
	svc.EXPECT().ListCopies(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	svc.EXPECT().ActiveCopies(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, item service.Item) ([]service.Item, error) {
		return []service.Item{item}, nil
	}).Maybe()
	svc.EXPECT().ListRetailers(mock.Anything).Return(nil, nil).Maybe()
	svc.EXPECT().PendingPhotoBackground(mock.Anything, mock.Anything).Return(service.QueuedPhotoBackground{}, nil).Maybe()
	handler := handlers.NewItemHandler(logger, svc)
	return handler, svc
}

func authedRequest(t *testing.T, method, target string, body io.Reader, userID uuid.UUID) *http.Request {
	t.Helper()

	req := httptest.NewRequest(method, target, body)
	req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
	return req
}

func TestCreateItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name: "success",
			body: `{"name":"Blue Shirt","category":"Tops","brand":"Uniqlo"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       uuid.Must(uuid.NewV7()),
					UserID:   userID,
					Name:     "Blue Shirt",
					Category: "Tops",
					Brand:    "Uniqlo",
				}, nil)
			},
			wantStatus: http.StatusCreated,
			wantInBody: "Blue Shirt",
		},
		{
			name:       "invalid json",
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error empty name",
			body:       `{"name":"","category":"Tops"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "size error",
			body: `{"name":"Blue Shirt","category":"Tops","size":{"system":"uk","value":"9"}}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.SizeSystemError{System: service.SizeUK, Category: "Tops"})
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Size system UK isn&#39;t used for Tops",
		},
		{
			name: "service error",
			body: `{"name":"Blue Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPost, "/api/items", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.CreateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestGetItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	lastWorn := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		pathID        string
		setupMock     func(*mocks.MockItemService)
		setupOutfits  func(*testing.T, *handlers.ItemHandler)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
		wantToast     bool
	}{
		{
			name:   "success without outfits",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Test Shirt", fmt.Sprintf(`href="/outfits/new?items=%s"`, itemID), "+ New outfit with this"},
			wantNotInBody: []string{"In 0 outfit", "In 1 outfit"},
		},
		{
			name:   "success with outfits",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			setupOutfits: func(t *testing.T, handler *handlers.ItemHandler) {
				outfits := mocks.NewMockOutfitGetter(t)
				outfits.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return([]service.Outfit{
					{ID: outfitID, Name: "Saturday Market Run", WornCount: 2, LastWorn: lastWorn},
				}, nil)
				handler.WithOutfits(outfits)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Test Shirt", "In 1 outfit", "Saturday Market Run", "Worn 2× · 14 Dec 2026"},
		},
		{
			name:   "empty outfits hides the heading",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			setupOutfits: func(t *testing.T, handler *handlers.ItemHandler) {
				outfits := mocks.NewMockOutfitGetter(t)
				outfits.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(nil, nil)
				handler.WithOutfits(outfits)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"+ New outfit with this"},
			wantNotInBody: []string{"In 0 outfit", "In 1 outfit"},
		},
		{
			name:   "outfit lookup error",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Test Shirt", Category: "Tops"}, nil)
			},
			setupOutfits: func(t *testing.T, handler *handlers.ItemHandler) {
				outfits := mocks.NewMockOutfitGetter(t)
				outfits.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(nil, assert.AnError)
				handler.WithOutfits(outfits)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)
			allowPendingPhotos(svc, itemID)
			if tt.setupOutfits != nil {
				tt.setupOutfits(t, handler)
			}

			req := authedRequest(t, http.MethodGet, "/items/{id}", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.GetItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestListItems(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
	}{
		{
			name: "success",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ListItems(mock.Anything).Return([]service.Item{
					{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Shirt 1", Category: "Tops"},
					{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Shirt 2", Category: "Bottoms"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Shirt 1",
		},
		{
			name: "empty list",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "[]",
		},
		{
			name: "service error",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodGet, "/api/items", nil, userID)
			w := httptest.NewRecorder()

			handler.ListItems(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
		})
	}
}

func TestUpdateItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		body       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "success",
			pathID: itemID.String(),
			body:   `{"name":"Updated Shirt","category":"Bottoms"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Updated Shirt",
					Category: "Bottoms",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Updated Shirt",
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			body:       `{"name":"Shirt","category":"Tops"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "invalid json",
			pathID:     itemID.String(),
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error bad category",
			pathID:     itemID.String(),
			body:       `{"name":"Shirt","category":"InvalidCategory"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			body:   `{"name":"Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "valid shoe size",
			pathID: itemID.String(),
			body:   `{"name":"Boot","category":"Shoes","size":{"system":"uk","value":"9","fit":"small"}}`,
			setupMock: func(svc *mocks.MockItemService) {
				want := service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "9"}, Fit: service.FitSmall}
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
					return assert.ObjectsAreEqual(want, in.Size)
				})).Return(service.Item{ID: itemID, Name: "Boot", Category: "Shoes"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Boot",
		},
		{
			name:   "stale size system after category change",
			pathID: itemID.String(),
			body:   `{"name":"Boot","category":"Tops","size":{"system":"uk","value":"9"}}`,
			setupMock: func(svc *mocks.MockItemService) {
				_, err := service.NormalizeSize("Tops", service.Size{System: service.SizeUK, Value: "9"})
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{}, err)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Size system UK isn&#39;t used for Tops",
			wantToast:  true,
		},
		{
			name:       "invalid fit rejected by validator",
			pathID:     itemID.String(),
			body:       `{"name":"Boot","category":"Shoes","size":{"system":"uk","value":"9","fit":"tiny"}}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			body:   `{"name":"Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}

	t.Run("price and source url", func(t *testing.T) {
		t.Parallel()

		priceTests := []struct {
			name       string
			body       string
			wantPrice  *service.Money
			wantStatus int
			wantInBody string
		}{
			{name: "decimal price", body: `{"name":"S","category":"Tops","price":"79.99","currency":"GBP","source_url":"https://shop.example/s"}`, wantPrice: &service.Money{Minor: 7999, Currency: "GBP"}, wantStatus: http.StatusOK},
			{name: "one decimal", body: `{"name":"S","category":"Tops","price":"5.5","currency":"EUR"}`, wantPrice: &service.Money{Minor: 550, Currency: "EUR"}, wantStatus: http.StatusOK},
			{name: "whole price", body: `{"name":"S","category":"Tops","price":"12","currency":"USD"}`, wantPrice: &service.Money{Minor: 1200, Currency: "USD"}, wantStatus: http.StatusOK},
			{name: "no price", body: `{"name":"S","category":"Tops","currency":"GBP"}`, wantStatus: http.StatusOK},
			{name: "three decimals", body: `{"name":"S","category":"Tops","price":"1.999","currency":"GBP"}`, wantStatus: http.StatusBadRequest, wantInBody: "Price must be"},
			{name: "negative", body: `{"name":"S","category":"Tops","price":"-5","currency":"GBP"}`, wantStatus: http.StatusBadRequest, wantInBody: "Price must be"},
			{name: "not a number", body: `{"name":"S","category":"Tops","price":"abc","currency":"GBP"}`, wantStatus: http.StatusBadRequest, wantInBody: "Price must be"},
			{name: "price without currency", body: `{"name":"S","category":"Tops","price":"10"}`, wantStatus: http.StatusBadRequest, wantInBody: "required with"},
			{name: "bad currency", body: `{"name":"S","category":"Tops","price":"10","currency":"XYZ1"}`, wantStatus: http.StatusBadRequest, wantInBody: "currency code"},
			{name: "non http source url", body: `{"name":"S","category":"Tops","source_url":"javascript:alert(1)"}`, wantStatus: http.StatusBadRequest, wantInBody: "valid URL"},
		}

		for _, tt := range priceTests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, svc := setupMockTest(t)
				if tt.wantStatus == http.StatusOK {
					svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
						return assert.ObjectsAreEqual(tt.wantPrice, in.Price)
					})).Return(service.Item{ID: itemID, Price: tt.wantPrice}, nil)
				}

				req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(tt.body), userID)
				req.Header.Set("Content-Type", "application/json")
				req.SetPathValue("id", itemID.String())
				w := httptest.NewRecorder()

				handler.UpdateItem(w, req)

				assert.Equal(t, tt.wantStatus, w.Code)
				if tt.wantInBody != "" {
					assert.Contains(t, w.Body.String(), tt.wantInBody)
				}
			})
		}
	})

	t.Run("form encoded success with htmx", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		handler, svc := setupMockTest(t)
		svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
			return in.Price != nil && *in.Price == service.Money{Minor: 4950, Currency: "GBP"}
		})).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Olive Green Dress Shirt",
			Category: "Tops",
		}, nil)

		form := url.Values{}
		form.Set("name", "Olive Green Dress Shirt")
		form.Set("description", "A slim-fit cotton dress shirt")
		form.Set("category", "Tops")
		form.Set("brand", "MR MARVIS")
		form.Set("color", "Olive Green")
		form.Set("size", "M")
		form.Set("price", "49.50")
		form.Set("currency", "GBP")

		req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.SetPathValue("id", itemID.String())
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "toast-container")
		assert.Equal(t, fmt.Sprintf("/items/%s", itemID.String()), w.Header().Get("HX-Redirect"))
	})

	t.Run("return to outfit", func(t *testing.T) {
		t.Parallel()

		outfitPath := fmt.Sprintf("/outfits/%s/edit", uuid.Must(uuid.NewV7()))
		returnTests := []struct {
			name         string
			contentType  string
			body         string
			wantRedirect string
			wantToast    string
		}{
			{
				name:         "valid form return_to",
				contentType:  "application/x-www-form-urlencoded",
				body:         url.Values{"name": {"Tee"}, "category": {"Tops"}, "return_to": {outfitPath}}.Encode(),
				wantRedirect: outfitPath,
				wantToast:    "Item saved · back to your outfit",
			},
			{
				name:         "valid json return_to",
				contentType:  "application/json",
				body:         fmt.Sprintf(`{"name":"Tee","category":"Tops","return_to":%q}`, outfitPath),
				wantRedirect: outfitPath,
				wantToast:    "Item saved · back to your outfit",
			},
			{
				name:         "external return_to falls back to item",
				contentType:  "application/x-www-form-urlencoded",
				body:         url.Values{"name": {"Tee"}, "category": {"Tops"}, "return_to": {"https://evil.example"}}.Encode(),
				wantRedirect: fmt.Sprintf("/items/%s", itemID),
				wantToast:    "Item updated",
			},
			{
				name:         "traversal return_to falls back to item",
				contentType:  "application/x-www-form-urlencoded",
				body:         url.Values{"name": {"Tee"}, "category": {"Tops"}, "return_to": {outfitPath + "/../../admin"}}.Encode(),
				wantRedirect: fmt.Sprintf("/items/%s", itemID),
				wantToast:    "Item updated",
			},
		}

		for _, tt := range returnTests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, svc := setupMockTest(t)
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).
					Return(service.Item{ID: itemID, Name: "Tee", Category: "Tops"}, nil)

				req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(tt.body), userID)
				req.Header.Set("Content-Type", tt.contentType)
				req.Header.Set("HX-Request", "true")
				req.SetPathValue("id", itemID.String())
				w := httptest.NewRecorder()

				handler.UpdateItem(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
				assert.Contains(t, w.Body.String(), tt.wantToast)
			})
		}
	})
}

func TestUnitUpdateItem_ReviewFormSize(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	handler, svc := setupMockTest(t)
	want := service.ItemSize{
		Main:    &service.Size{System: service.SizeUK, Value: "9"},
		Extra:   []service.Size{{System: service.SizeEU, Value: "43"}},
		Fit:     service.FitSmall,
		FitNote: "tight toe",
	}
	svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
		return assert.ObjectsAreEqual(want, in.Size)
	})).Return(service.Item{ID: itemID, UserID: userID, Name: "Boot", Category: "Shoes"}, nil)

	form := url.Values{
		"name":                {"Boot"},
		"category":            {"Shoes"},
		"size_system":         {"uk"},
		"size_value":          {"9"},
		"size_extra_system[]": {"eu"},
		"size_extra_value[]":  {"43"},
		"size_fit":            {"small"},
		"size_fit_note":       {"tight toe"},
	}
	req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.SetPathValue("id", itemID.String())
	w := httptest.NewRecorder()

	handler.UpdateItem(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestUnitEditItemReturnTo(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	outfitPath := fmt.Sprintf("/outfits/%s/edit", outfitID)

	tests := []struct {
		name        string
		returnTo    string
		setupOutfit func(*mocks.MockOutfitGetter)
		want        []string
		missing     []string
	}{
		{
			name:     "valid return_to shows outfit name",
			returnTo: outfitPath,
			setupOutfit: func(o *mocks.MockOutfitGetter) {
				o.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Saturday Market Run"}, nil)
			},
			want: []string{"↩ Editing for outfit", "Saturday Market Run", fmt.Sprintf(`name="return_to" value="%s"`, outfitPath), "Save &amp; back to outfit"},
		},
		{
			name:     "outfit lookup failure still offers the way back",
			returnTo: outfitPath,
			setupOutfit: func(o *mocks.MockOutfitGetter) {
				o.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			want:    []string{"Back to outfit", fmt.Sprintf(`name="return_to" value="%s"`, outfitPath), "Save &amp; back to outfit"},
			missing: []string{"Editing for outfit"},
		},
		{
			name:        "invalid return_to is ignored",
			returnTo:    "https://evil.example",
			setupOutfit: func(*mocks.MockOutfitGetter) {},
			want:        []string{">Save<"},
			missing:     []string{"Editing for outfit", "Back to outfit", `name="return_to"`, "evil.example"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			outfits := mocks.NewMockOutfitGetter(t)
			handler.WithOutfits(outfits)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Veja V-10", Category: "Shoes"}, nil)
			svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return(nil, nil)
			allowPendingPhotos(svc, itemID)
			tt.setupOutfit(outfits)

			req := authedRequest(t, http.MethodGet, "/items/{id}/edit", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", itemID.String())
			req.URL.RawQuery = url.Values{"return_to": {tt.returnTo}}.Encode()
			w := httptest.NewRecorder()

			handler.EditItem(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitUpdateItem_CareAndAcquired(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	nextWeek := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)

	tests := []struct {
		name         string
		care         string
		acquired     string
		wantStatus   int
		wantInBody   string
		wantCare     string
		wantAcquired string
		serviceErr   error
	}{
		{name: "acquired after it left", acquired: "2024-03-15", serviceErr: service.ErrAcquiredAfterLeftOn, wantStatus: http.StatusBadRequest, wantAcquired: "2024-03-15", wantInBody: "Acquired date can&#39;t be after it left"},
		{name: "both set", care: "  Wash 30°C\nNo tumble  ", acquired: "2024-03-15", wantStatus: http.StatusOK, wantCare: "Wash 30°C\nNo tumble", wantAcquired: "2024-03-15"},
		{name: "both empty", wantStatus: http.StatusOK},
		{name: "tomorrow allowed for timezones ahead of UTC", acquired: tomorrow, wantStatus: http.StatusOK, wantAcquired: tomorrow},
		{name: "future date rejected", acquired: nextWeek, wantStatus: http.StatusBadRequest, wantInBody: "can&#39;t be in the future"},
		{name: "bad date rejected", acquired: "15/03/2024", wantStatus: http.StatusBadRequest},
		{name: "care over 2000 chars rejected", care: strings.Repeat("x", 2001), wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus == http.StatusOK || tt.serviceErr != nil {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
					return in.WashingDetails == tt.wantCare && dateString(in.AcquiredOn) == tt.wantAcquired
				})).Return(service.Item{ID: itemID}, tt.serviceErr)
			}

			form := url.Values{"name": {"Shirt"}, "category": {"Tops"}, "washing_details": {tt.care}, "acquired_on": {tt.acquired}}
			req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestDeleteItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantToast  bool
	}{
		{
			name:   "success",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().DeleteItem(mock.Anything, itemID).Return(nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().DeleteItem(mock.Anything, itemID).Return(service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().DeleteItem(mock.Anything, itemID).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodDelete, "/items/{id}", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.DeleteItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestUnitItemHandler_SetArchived(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	leftOn := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		archive      bool
		form         url.Values
		json         string
		pathID       string
		err          error
		skipService  bool
		wantStatus   int
		wantRefresh  bool
		wantRedirect string
		wantFlash    flash.Kind
		wantBody     string
		wantNote     string
		wantDetails  service.ArchiveDetails
	}{
		{name: "archive from insights refreshes in place", archive: true, pathID: itemID.String(), wantStatus: http.StatusOK, wantRefresh: true, wantFlash: flash.ItemArchived},
		{
			name: "archive from item page goes to wardrobe", archive: true, form: url.Values{"note": {"sold on Vinted"}, "then": {"wardrobe"}}, pathID: itemID.String(),
			wantStatus: http.StatusOK, wantRedirect: "/wardrobe", wantFlash: flash.ItemArchived, wantNote: "sold on Vinted",
		},
		{
			name: "chips amount and date pass through", archive: true, pathID: itemID.String(),
			form: url.Values{
				"then": {"wardrobe"}, "destination": {"sold"}, "why": {"doesnt_fit"}, "amount": {"35"}, "currency": {"GBP"}, "left_on": {"2026-12-03"},
			},
			wantStatus: http.StatusOK, wantRedirect: "/wardrobe", wantFlash: flash.ItemArchived,
			wantDetails: service.ArchiveDetails{Destination: "sold", Why: "doesnt_fit", Amount: &service.Money{Minor: 3500, Currency: "GBP"}, LeftOn: &leftOn},
		},
		{
			name: "edit details stays on the item", archive: true, pathID: itemID.String(), form: url.Values{"then": {"item"}, "destination": {"donated"}},
			wantStatus: http.StatusOK, wantRefresh: true, wantFlash: flash.ItemArchiveSaved, wantDetails: service.ArchiveDetails{Destination: "donated"},
		},
		{name: "invalid then", archive: true, form: url.Values{"then": {"calendar"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: `role="alert"`},
		{name: "unknown destination", archive: true, form: url.Values{"destination": {"eaten"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid value for Destination."},
		{name: "unknown why", archive: true, form: url.Values{"why": {"bored"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid value for Why."},
		{name: "bad amount", archive: true, form: url.Values{"destination": {"sold"}, "amount": {"1.999"}, "currency": {"GBP"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Amount must be a positive amount like 35.00"},
		{name: "amount without currency", archive: true, form: url.Values{"destination": {"sold"}, "amount": {"10"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid value for Currency."},
		{name: "bad date", archive: true, form: url.Values{"left_on": {"03/12/2026"}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid value for LeftOn."},
		{name: "note too long", archive: true, form: url.Values{"note": {strings.Repeat("x", 201)}}, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Use at most 200 characters."},
		{name: "left on in the future", archive: true, pathID: itemID.String(), err: service.ErrLeftOnInFuture, wantStatus: http.StatusBadRequest, wantBody: "Left date can&#39;t be in the future"},
		{name: "left on before acquired", archive: true, pathID: itemID.String(), err: service.ErrLeftOnBeforeAcquired, wantStatus: http.StatusBadRequest, wantBody: "Left date can&#39;t be before you got it"},
		{name: "amount not allowed", archive: true, pathID: itemID.String(), err: service.ErrArchiveAmountNotAllowed, wantStatus: http.StatusBadRequest, wantBody: "Only sold or returned items have an amount"},
		{name: "unarchive from toast", json: `{"from":"toast"}`, pathID: itemID.String(), wantStatus: http.StatusOK, wantRefresh: true, wantFlash: flash.ItemRestored},
		{name: "unarchive from item menu", json: `{}`, pathID: itemID.String(), wantStatus: http.StatusOK, wantRefresh: true, wantFlash: flash.ItemUnarchived},
		{name: "unarchive without body", pathID: itemID.String(), wantStatus: http.StatusOK, wantRefresh: true, wantFlash: flash.ItemUnarchived},
		{name: "unarchive invalid from", json: `{"from":"email"}`, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "must be one of: toast"},
		{name: "unarchive malformed body", json: `{`, pathID: itemID.String(), skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid unarchive request"},
		{name: "invalid uuid", archive: true, pathID: "nope", skipService: true, wantStatus: http.StatusBadRequest, wantBody: "Invalid item ID"},
		{name: "not found", archive: true, pathID: itemID.String(), err: service.ErrItemNotFound, wantStatus: http.StatusNotFound, wantBody: "Item not found"},
		{name: "service error", pathID: itemID.String(), err: assert.AnError, wantStatus: http.StatusInternalServerError, wantBody: "Failed to update item"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if !tt.skipService {
				svc.EXPECT().SetItemArchived(mock.Anything, service.SetItemArchivedInput{ItemID: itemID, Archived: tt.archive, Note: tt.wantNote, Details: tt.wantDetails}).Return(service.Item{ID: itemID}, tt.err)
			}

			var body io.Reader
			switch {
			case tt.form != nil:
				body = strings.NewReader(tt.form.Encode())
			case tt.json != "":
				body = strings.NewReader(tt.json)
			}
			req := authedRequest(t, http.MethodPost, "/items/{id}/archive", body, userID)
			switch {
			case tt.form != nil:
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			case tt.json != "":
				req.Header.Set("Content-Type", "application/json")
			}
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			if tt.archive {
				handler.ArchiveItem(w, req)
			} else {
				handler.UnarchiveItem(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRefresh, w.Header().Get("HX-Refresh") == "true")
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantBody)
			assertFlash(t, w, tt.wantFlash, itemID)
		})
	}
}

func TestUnitCloneItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	cloneID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		pathID       string
		err          error
		wantStatus   int
		wantRedirect string
		wantBody     string
	}{
		{name: "redirects to the clone's edit page", pathID: itemID.String(), wantStatus: http.StatusOK, wantRedirect: fmt.Sprintf("/items/%s/edit", cloneID), wantBody: "Item cloned"},
		{name: "invalid uuid", pathID: "nope", wantStatus: http.StatusBadRequest, wantBody: "Invalid item ID"},
		{name: "not found", pathID: itemID.String(), err: service.ErrItemNotFound, wantStatus: http.StatusNotFound, wantBody: "Item not found"},
		{name: "service error", pathID: itemID.String(), err: assert.AnError, wantStatus: http.StatusInternalServerError, wantBody: "Failed to clone item"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.pathID == itemID.String() {
				svc.EXPECT().CloneItem(mock.Anything, userID, itemID).Return(service.Item{ID: cloneID}, tt.err)
			}

			req := authedRequest(t, http.MethodPost, "/items/{id}/clone", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.CloneItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantBody)
		})
	}
}

func TestUploadAndAnalyze(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name           string
		buildReq       func() *http.Request
		setupMock      func(*mocks.MockItemService)
		wantStatus     int
		wantRedirectID string
		wantInBody     string
		wantToast      bool
	}{
		{
			name: "success",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, mock.Anything, mock.MatchedBy(func(input service.UploadAndAnalyzeManyInput) bool {
					return len(input.Files) == 1 && input.Files[0].Filename == "test.png" && len(input.Files[0].ImageData) > 0
				})).Return(service.UploadAndAnalyzeManyResult{}, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, mock.Anything, int32(20)).Return([]service.ItemUpload{{ID: uuid.Must(uuid.NewV7()), SourceFilename: "test.png", Status: service.ItemUploadStatusQueued}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Uploads queued for analysis",
		},
		{
			name: "webp photo",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "photo.webp")
				_, _ = part.Write(testWebPBytes)
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, mock.Anything, mock.Anything).Return(service.UploadAndAnalyzeManyResult{}, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, mock.Anything, int32(20)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Uploads queued for analysis",
		},
		{
			name: "photo smaller than 512 bytes",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "tiny.png")
				_, _ = part.Write(testPNGBytes)
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, mock.Anything, mock.Anything).Return(service.UploadAndAnalyzeManyResult{}, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, mock.Anything, int32(20)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Uploads queued for analysis",
		},
		{
			name: "no image file",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "short non-image",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "tiny.png")
				_, _ = part.Write([]byte("hello"))
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Only JPG, PNG or WebP allowed",
		},
		{
			name: "service error",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, mock.Anything, mock.Anything).Return(service.UploadAndAnalyzeManyResult{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := tt.buildReq()
			w := httptest.NewRecorder()

			handler.UploadAndAnalyze(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantRedirectID != "" {
				redirect := w.Header().Get("HX-Redirect")
				assert.Contains(t, redirect, tt.wantRedirectID)
				assert.Contains(t, redirect, "/edit")
			}
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestUnitUpload_RemoveBackgroundToggle(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		fields   map[string]string
		wantKeep bool
	}{
		{name: "analyse removes when checked", fields: map[string]string{"remove_background": "1"}, wantKeep: false},
		{name: "analyse keeps when unchecked", wantKeep: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)

			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			for k, v := range tt.fields {
				_ = writer.WriteField(k, v)
			}
			part, _ := writer.CreateFormFile("image", "tee.png")
			_, _ = part.Write(testLargePNGBytes)
			_ = writer.Close()
			req := authedRequest(t, http.MethodPost, "/items/upload", &buf, userID)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			w := httptest.NewRecorder()

			svc.EXPECT().UploadAndAnalyzeMany(mock.Anything, userID, mock.MatchedBy(func(input service.UploadAndAnalyzeManyInput) bool {
				return input.KeepBackground == tt.wantKeep
			})).Return(service.UploadAndAnalyzeManyResult{}, nil)
			svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
			handler.UploadAndAnalyze(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func TestEditItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		query      string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "returns 200 with edit page and AI badge",
			pathID: itemID.String(),
			query:  "source=ai",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
				svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return(service.CommonMaterials, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "AI analysed",
		},
		{
			name:   "returns 200 with edit page without AI badge",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
				svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return(service.CommonMaterials, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Test Shirt",
		},
		{
			name:       "returns 400 when path ID is not a UUID",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "returns 404 when item does not exist",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "returns 500 when service fails",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)
			allowPendingPhotos(svc, itemID)

			req := authedRequest(t, http.MethodGet, "/items/{id}/edit", nil, userID)
			req.SetPathValue("id", tt.pathID)
			if tt.query != "" {
				req.URL.RawQuery = tt.query
			}
			w := httptest.NewRecorder()

			handler.EditItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func dateString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func TestUnitItemHandler_ListUploadQueue(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
	}{
		{
			name: "renders the inline queue card",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{{
					ID:             uuid.Must(uuid.NewV7()),
					SourceFilename: "shirt.jpg",
					Status:         service.ItemUploadStatusCompleted,
					CreatedItem:    &service.ItemUploadCreatedItem{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt"},
					UpdatedAt:      time.Now(),
				}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: `id="item-upload-queue-card"`,
		},
		{
			name: "service error returns 500",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, errors.New("boom"))
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodGet, "/items/new/queue", nil, userID)
			w := httptest.NewRecorder()
			handler.ListUploadQueue(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
		})
	}
}

func TestUnitItemHandler_CreateByHand(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	newItemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInput  *service.CreateItemInput
		wantHeader string
		wantBody   string
	}{
		{
			name: "creates item without photo and redirects to edit",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {"Tops"},
				"brand":    {"Uniqlo"},
				"color":    {"Blue"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{
					Name:     "Blue Shirt",
					Category: "Tops",
					Brand:    "Uniqlo",
					Color:    "Blue",
					Quantity: 1,
				}).Return(service.Item{
					ID:       newItemID,
					UserID:   userID,
					Name:     "Blue Shirt",
					Category: "Tops",
					Brand:    "Uniqlo",
					Color:    "Blue",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/items/%s/edit", newItemID.String()),
			wantBody:   "toast-container",
		},
		{
			name: "empty category defaults to Tops",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {""},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{
					Name:     "Blue Shirt",
					Category: "Tops",
					Quantity: 1,
				}).Return(service.Item{
					ID:       newItemID,
					UserID:   userID,
					Name:     "Blue Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/items/%s/edit", newItemID.String()),
		},
		{
			name: "size error returns 400 with message",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {"Tops"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{}, service.SizeSystemError{System: service.SizeUK, Category: "Tops"})
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   "Size system UK isn&#39;t used for Tops",
		},
		{
			name: "empty name returns 400 without redirect",
			form: url.Values{
				"name":     {""},
				"category": {"Tops"},
			},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantBody:   "toast-container",
		},
		{
			name: "unknown category returns 400 without redirect",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {"Hats"},
			},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantBody:   "toast-container",
		},
		{
			name: "service error returns 500",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {"Tops"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
		{
			name: "invalid item returns 400 without redirect",
			form: url.Values{
				"name":     {"Blue Shirt"},
				"category": {"Tops"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{}, service.ErrInvalidItem)
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   "toast-container",
		},
		{
			name: "parses price currency size and source url",
			form: url.Values{
				"name":        {"Brown Loafers"},
				"category":    {"Shoes"},
				"brand":       {"Dr Martens"},
				"size_system": {"uk"},
				"size_value":  {"9"},
				"price":       {"75.00"},
				"currency":    {"GBP"},
				"source_url":  {"https://shop.example/loafers"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{
					Name:      "Brown Loafers",
					Category:  "Shoes",
					Brand:     "Dr Martens",
					Size:      service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "9"}},
					Price:     &service.Money{Minor: 7500, Currency: "GBP"},
					SourceURL: "https://shop.example/loafers",
					Quantity:  1,
				}).Return(service.Item{
					ID: newItemID, UserID: userID, Name: "Brown Loafers", Category: "Shoes",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/items/%s/edit", newItemID.String()),
		},
		{
			name: "quantity creates copies in one go",
			form: url.Values{"name": {"Navy socks"}, "category": {"Accessories"}, "quantity": {"4"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().CreateItem(mock.Anything, userID, service.CreateItemInput{Name: "Navy socks", Category: "Accessories", Quantity: 4}).
					Return(service.Item{ID: newItemID, Name: "Navy socks", CopyCount: 4}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/items/%s/edit", newItemID.String()),
			wantBody:   "Navy socks ×4 added",
		},
		{
			name:       "quantity above twelve is refused",
			form:       url.Values{"name": {"Navy socks"}, "category": {"Accessories"}, "quantity": {"13"}},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "quantity zero is refused",
			form:       url.Values{"name": {"Navy socks"}, "category": {"Accessories"}, "quantity": {"0"}},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "non-numeric quantity is refused",
			form:       url.Values{"name": {"Navy socks"}, "category": {"Accessories"}, "quantity": {"lots"}},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			body := tt.form.Encode()
			req := authedRequest(t, http.MethodPost, "/items/by-hand", strings.NewReader(body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.CreateByHand(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantHeader != "" {
				assert.Equal(t, tt.wantHeader, w.Header().Get("HX-Redirect"))
			} else {
				assert.Empty(t, w.Header().Get("HX-Redirect"))
			}
			if tt.wantBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestUnitItemHandler_ShowNewItemPrefill(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	wantID := uuid.Must(uuid.NewV7())

	wantStore := servicemocks.NewMockWishlistStore(t)
	wantStore.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{
		ID:       wantID,
		Kind:     service.WantProduct,
		Name:     "Brown Loafers",
		Category: "Shoes",
		Brand:    "Dr Martens",
		Size:     &service.Size{System: service.SizeUK, Value: "9"},
		Links: []service.WantLink{{
			URL:   "https://shop.example/loafers",
			Price: &service.Money{Minor: 7500, Currency: "GBP"},
		}},
	}, nil).Once()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := mocks.NewMockItemService(t)
	items.EXPECT().ListRetailers(mock.Anything).Return([]string{"Selfridges"}, nil).Once()
	handler := handlers.NewItemHandler(logger, items).WithWants(wantStore)

	req := authedRequest(t, http.MethodGet, "/items/new?want="+wantID.String(), nil, userID)
	w := httptest.NewRecorder()

	handler.ShowNewItem(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, `value="Brown Loafers"`)
	assert.Contains(t, body, `value="Dr Martens"`)
	assert.Contains(t, body, `value="https://shop.example/loafers"`)
	assert.Contains(t, body, "75.00")
	assert.Contains(t, body, "byHand: true")
}

func TestUnitItemHandler_ShowNewItemShareTarget(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	items := mocks.NewMockItemService(t)
	items.EXPECT().ListRetailers(mock.Anything).Return(nil, nil).Maybe()
	handler := handlers.NewItemHandler(logger, items)

	tests := []struct {
		name    string
		query   string
		want    string
		missing string
	}{
		{
			name:  "shared url pre-fills the import links box",
			query: "?url=https%3A%2F%2Fshop.example%2Fshirt",
			want:  ">https://shop.example/shirt</textarea>",
		},
		{
			name:  "shared text falls back when there is no url",
			query: "?text=https%3A%2F%2Fshop.example%2Fshoes",
			want:  ">https://shop.example/shoes</textarea>",
		},
		{
			name:  "url wins over text when both are shared",
			query: "?url=https%3A%2F%2Fshop.example%2Fshirt&text=ignore%20me",
			want:  ">https://shop.example/shirt</textarea>",
		},
		{
			name:    "no share params leaves the box empty",
			query:   "",
			missing: "shop.example",
		},
		{
			name:  "shared photos land with the upload feed first",
			query: "?shared=1",
			want:  `id="new-item-uploads" class="order-first`,
		},
		{
			name:    "a plain visit keeps the upload feed beside the forms",
			query:   "",
			missing: "order-first",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := authedRequest(t, http.MethodGet, "/items/new"+tt.query, nil, userID)
			w := httptest.NewRecorder()

			handler.ShowNewItem(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			if tt.want != "" {
				assert.Contains(t, w.Body.String(), tt.want)
			}
			if tt.missing != "" {
				assert.NotContains(t, w.Body.String(), tt.missing)
			}
		})
	}
}

func assertFlash(t *testing.T, w *httptest.ResponseRecorder, want flash.Kind, id uuid.UUID) {
	t.Helper()

	var found *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == flash.CookieName {
			found = c
		}
	}
	if want == "" {
		assert.Nil(t, found, "no flash cookie")
		return
	}
	require.NotNil(t, found, "flash cookie set")
	got, err := flash.Decode(found.Value)
	require.NoError(t, err)
	assert.Equal(t, flash.Message{Kind: want, IDs: []uuid.UUID{id}}, got)
}
