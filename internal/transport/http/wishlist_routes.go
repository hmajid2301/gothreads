package http

import (
	"github.com/go-pkgz/routegroup"

	"gothreads/internal/transport/http/handlers"
)

func registerWishlistRoutes(authed *routegroup.Bundle, h *handlers.WishlistHandler) {
	authed.HandleFunc("GET /wishlist", h.Show)
	authed.HandleFunc("POST /wishlist", h.Create)
	authed.HandleFunc("POST /items/{id}/wishlist", h.FromItem)
	wishlist := authed.Mount("/wishlist")
	wishlist.HandleFunc("GET /new", h.New)
	wishlist.HandleFunc("GET /{id}", h.Detail)
	wishlist.HandleFunc("POST /check-link", h.CheckLink)
	wishlist.HandleFunc("POST /{id}/buy-check", h.BuyCheck)
	wishlist.HandleFunc("GET /{id}/buy-check", h.BuyCheckStatus)
	wishlist.HandleFunc("GET /{id}/edit", h.EditForm)
	wishlist.HandleFunc("POST /{id}/edit", h.Edit)
	wishlist.HandleFunc("POST /{id}/remove", h.Remove)
	wishlist.HandleFunc("POST /{id}/links", h.AddLink)

	listing := wishlist.Mount("/{id}/links/{linkID}")
	listing.HandleFunc("POST /remove", h.RemoveLink)
	listing.HandleFunc("POST /check-price", h.CheckPrice)
	listing.HandleFunc("POST /refresh", h.RefreshLink)
	listing.HandleFunc("GET /image", h.LinkImage)
	listing.HandleFunc("POST /brand", h.EditBrand)

	registerWishlistPhotoRoutes(wishlist.Mount("/{id}"), h)
	registerWishlistPhotoRoutes(listing, h)
}

func registerWishlistPhotoRoutes(group *routegroup.Bundle, h *handlers.WishlistHandler) {
	group.HandleFunc("POST /photos", h.UploadPhoto)
	group.HandleFunc("GET /photos/{photoID}", h.Photo)
	group.HandleFunc("POST /photos/{photoID}/remove", h.RemovePhoto)
}
