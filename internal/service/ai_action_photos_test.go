package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitStyleMatchesDisclosurePhotoCount(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	items := disclosureItems(owner)
	base := items[0]
	queries := mocks.NewMockItemQueries(t)
	matcher := mocks.NewMockStyleMatcher(t)
	storage := disclosurePhotoStorage(t)
	expectItemWithPhotos(queries, db.Item{ID: base.ID, UserID: owner, Name: base.Name, Category: base.Category, ImageUrl: &base.ImageURL}, nil)
	rows := make([]db.ListItemsRow, 0, len(items)-1)
	for _, item := range items[1:] {
		rows = append(rows, db.ListItemsRow{Item: db.Item{ID: item.ID, UserID: owner, Name: item.Name, Category: item.Category, ImageUrl: &item.ImageURL}})
	}
	queries.EXPECT().ListItems(mock.Anything, false).Return(rows, nil).Once()
	svc := service.NewItemService(service.NewItemServiceInput{Queries: queries, Images: service.ItemImagePipeline{Storage: storage}, AI: service.ItemAI{Matcher: matcher}})
	var photos []ai.RatingPhoto
	matcher.EXPECT().FindStyleMatches(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.StyleMatchInput) (ai.StyleMatchResult, error) {
		photos = in.Photos
		return ai.StyleMatchResult{MatchingItems: []ai.MatchedItem{{ID: in.Candidates[0].ID, Reason: "Works together", Score: 9}}}, nil
	}).Once()

	matches, err := svc.StyleMatches(ctx, base.ID)

	require.NoError(t, err)
	require.Len(t, matches, 1)
	require.Len(t, photos, service.AIActions[service.AIStyleMatches].MaxPhotos)
	require.Contains(t, photos[0].Label, "Selected garment")
}

func TestUnitOutfitNameDisclosurePhotoCount(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	items := disclosureItems(owner)
	ids := make([]uuid.UUID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	svc, _, lister, _, _ := newTestOutfitService(t)
	namer := mocks.NewMockOutfitNamer(t)
	svc.WithNamer(namer).WithPhotoStorage(disclosurePhotoStorage(t))
	lister.EXPECT().ListItemsByID(mock.Anything, ids).Return(items, nil).Once()
	var photos []ai.RatingPhoto
	namer.EXPECT().NameOutfit(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.NameOutfitInput) (ai.OutfitName, error) {
		photos = in.Photos
		return ai.OutfitName{Name: "Winter layers"}, nil
	}).Once()

	got, byAI, err := svc.NameOutfit(ctx, service.NameOutfitInput{ItemIDs: ids})

	require.NoError(t, err)
	require.True(t, byAI)
	require.Equal(t, "Winter layers", got.Name)
	require.Len(t, photos, service.AIActions[service.AIOutfitName].MaxPhotos)
}

func TestUnitBuyCheckDisclosurePhotoCount(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	_, deps := newTestBuyCheckService(t)
	want := buyCheckWant()
	want.Links[0].HasPreviewImage = true
	previews := mocks.NewMockWishlistStore(t)
	previews.EXPECT().GetWantLinkImage(mock.Anything, service.WantLinkKey{WantID: want.ID, LinkID: want.Links[0].ID}).Return(service.WantLinkImage{Data: harmonyTestPNG(t)}, nil).Once()
	svc := service.NewBuyCheckService(service.BuyCheckServiceInput{
		Photos: disclosurePhotoStorage(t), LinkPreviews: previews, Wishlist: deps.wishlist, Chart: deps.chart,
		Items: deps.items, Sizes: deps.sizes, AI: deps.ai, Jobs: deps.jobs, Dispatcher: deps.dispatcher,
	})
	id := uuid.Must(uuid.NewV7())
	deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, id).Return(nil).Once()
	deps.wishlist.EXPECT().GetWant(mock.Anything, want.ID).Return(want, nil).Twice()
	deps.chart.EXPECT().FindSizeChart(mock.Anything, want.Links[0].URL).Return(service.ProductPage{}, "", nil).Once()
	deps.wishlist.EXPECT().FillFromProduct(mock.Anything, want, service.ProductDetails{}).Once()
	deps.items.EXPECT().ListItems(mock.Anything).Return(disclosureItems(owner), nil).Once()
	deps.sizes.EXPECT().Page(mock.Anything).Return(service.SizesPage{}, nil).Once()
	var photos []ai.RatingPhoto
	deps.ai.EXPECT().ComparePurchasePhotos(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.PurchasePhotoInput) ([]string, error) {
		photos = in.Photos
		return []string{in.Candidates[0].ID}, nil
	}).Once()
	deps.ai.EXPECT().CheckPurchase(mock.Anything, mock.Anything).Return(ai.PurchaseVerdict{Verdict: "maybe", Reason: "Similar to an existing piece."}, nil).Once()
	deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).Return(nil).Once()

	require.NoError(t, svc.Process(ctx, id, want.ID))

	require.Len(t, photos, service.AIActions[service.AIBuyCheck].MaxPhotos)
	require.Equal(t, "Chosen product cover", photos[0].Label)
}

func disclosureItems(owner uuid.UUID) []service.Item {
	items := make([]service.Item, 8)
	for i := range items {
		items[i] = service.Item{ID: uuid.Must(uuid.NewV7()), UserID: owner, Name: fmt.Sprintf("Oxford %d", i), Category: "Tops", ImageURL: fmt.Sprintf("/images/items/%s/oxford-%d.png", owner, i)}
	}
	return items
}

func disclosurePhotoStorage(t *testing.T) *mocks.MockImageStorage {
	t.Helper()
	storage := mocks.NewMockImageStorage(t)
	storage.EXPECT().GetImage(mock.Anything, mock.Anything).Return(harmonyTestPNG(t), "image/png", nil)
	return storage
}
