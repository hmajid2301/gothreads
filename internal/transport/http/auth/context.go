package auth

import (
	"context"

	"gothreads/internal/identity"
)

type User = identity.User

func SetInContext(ctx context.Context, user User) context.Context {
	return identity.SetInContext(ctx, user)
}

func GetFromContext(ctx context.Context) User {
	return identity.GetFromContext(ctx)
}

func MustGetFromContext(ctx context.Context) User {
	return identity.MustGetFromContext(ctx)
}
