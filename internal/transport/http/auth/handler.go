package auth

import "net/http"

type AuthenticatedHandlerFunc func(http.ResponseWriter, *http.Request, User)

func WithAuthenticatedUser(next AuthenticatedHandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, MustGetFromContext(r.Context()))
	}
}
