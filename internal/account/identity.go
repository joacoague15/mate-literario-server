package account

import "context"

// Identity is the authenticated caller of a request, resolved from its
// session token. It is the only trusted source of "who is asking".
type Identity struct {
	SessionID int64
	UserID    int64
	IsAdmin   bool
}

type identityKey struct{}

// WithIdentity returns a copy of ctx that carries id.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFrom returns the identity stored by RequireAuth, if any.
func IdentityFrom(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}
