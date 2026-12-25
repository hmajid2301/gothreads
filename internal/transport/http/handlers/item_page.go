package handlers

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/gofrs/uuid/v5"
)

// A copy's wear or wash button posts for another item; its numbers must not replace this page's.
func onItemPage(r *http.Request, itemID uuid.UUID) bool {
	current := r.Header.Get("HX-Current-URL")
	if current == "" {
		return true
	}
	u, err := url.Parse(current)
	if err != nil {
		return false
	}
	return u.Path == fmt.Sprintf("/items/%s", itemID)
}
