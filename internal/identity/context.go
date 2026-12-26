package identity

import (
	"context"

	"github.com/gofrs/uuid/v5"
)

type contextKey string

var userContextKey = contextKey("identity.user")

type User struct {
	UserID          uuid.UUID
	Name            string
	Email           string
	IsAuthenticated bool
}

func SetInContext(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

func GetFromContext(ctx context.Context) User {
	val := ctx.Value(userContextKey)
	if val == nil {
		return User{IsAuthenticated: false}
	}

	user, ok := val.(User)
	if !ok {
		return User{IsAuthenticated: false}
	}

	return user
}

func MustGetFromContext(ctx context.Context) User {
	user := GetFromContext(ctx)
	if !user.IsAuthenticated {
		panic("user not in context — auth middleware missing?")
	}

	return user
}

var shareContextKey = contextKey("identity.share")

type Share struct {
	Token             string
	OwnerID           uuid.UUID
	OwnerName         string
	PasswordProtected bool
	OutfitID          *uuid.UUID
	CollectionID      *uuid.UUID
	ShowSizes         bool
}

func SetShareInContext(ctx context.Context, share Share) context.Context {
	return context.WithValue(ctx, shareContextKey, share)
}

func GetShareFromContext(ctx context.Context) (Share, bool) {
	share, ok := ctx.Value(shareContextKey).(Share)
	return share, ok && share.Token != ""
}
