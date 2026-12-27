// Package freshlogin lets oidc and oauth2 tell session.Renew that a login has
// just succeeded: when the visitor's old session ended meanwhile, the login
// starts a new one with nothing of the old in it, instead of being refused.
package freshlogin

import "context"

type key struct{}

// With marks ctx as that of a login that has just succeeded.
func With(ctx context.Context) context.Context { return context.WithValue(ctx, key{}, true) }

// Is reports whether ctx was marked by With.
func Is(ctx context.Context) bool { return ctx.Value(key{}) != nil }
