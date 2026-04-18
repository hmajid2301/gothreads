package auth

import (
	"context"

	"github.com/gofrs/uuid/v5"
)

type contextKey string

var ContextKey = contextKey("auth")

type User struct {
	UserID          uuid.UUID
	Name            string
	Email           string
	IsAuthenticated bool
}

func SetInContext(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, ContextKey, user)
}

func GetFromContext(ctx context.Context) User {
	val := ctx.Value(ContextKey)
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
	u := GetFromContext(ctx)
	if !u.IsAuthenticated {
		panic("user not in context — auth middleware missing?")
	}
	return u
}
