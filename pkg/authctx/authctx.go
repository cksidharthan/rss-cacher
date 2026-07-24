// Package authctx carries the authenticated principal across the request
// lifecycle and exposes the bearer-auth security requirement used to mark
// protected Huma operations. It is a leaf package so that both the router
// middleware and downstream handlers can depend on it without import cycles.
package authctx

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
)

// BearerAuthScheme is the OpenAPI security scheme name used to flag operations
// that require a valid auth token. The auth middleware only enforces auth on
// operations declaring this scheme.
const BearerAuthScheme = "bearer"

// Principal is the authenticated user resolved from the request's auth token.
type Principal struct {
	Token       string
	UserID      string
	Email       string
	Name        string
	IsSuperUser bool
	IsVerified  bool
}

// contextKey is an unexported type to avoid collisions with context keys
// defined in other packages.
type contextKey struct{}

var principalKey = contextKey{}

// WithPrincipal returns a copy of ctx carrying the given principal.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// FromContext returns the authenticated principal stored in ctx, if any.
func FromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey).(*Principal)
	return p, ok
}

// UserID returns the authenticated user id, or "" when the request is
// unauthenticated.
func UserID(ctx context.Context) string {
	if p, ok := FromContext(ctx); ok {
		return p.UserID
	}

	return ""
}

// Token returns the auth token used for the request, or "" when the request is
// unauthenticated.
func Token(ctx context.Context) string {
	if p, ok := FromContext(ctx); ok {
		return p.Token
	}

	return ""
}

// Protected marks a Huma operation as requiring a valid bearer token. Apply it
// as an operation option when registering a route, e.g.
//
//	huma.Post(api, "/feeds", c.handleCreateFeed, authctx.Protected)
func Protected(o *huma.Operation) {
	o.Security = append(o.Security, map[string][]string{BearerAuthScheme: {}})
}
