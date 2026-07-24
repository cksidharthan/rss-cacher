package router

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/cksidharthan/rss-cacher/pkg/authctx"
	"github.com/danielgtaylor/huma/v2"
	pb "github.com/pocketbase/pocketbase"
)

// bearerPrefix is the scheme prefix expected on the Authorization header.
const bearerPrefix = "Bearer "

// newAuthMiddleware returns a Huma middleware that validates the request's
// bearer token against pocketbase and, on success, stores the resolved
// principal (token, user id, email, ...) in the request context for
// downstream handlers via authctx.
//
// Auth is enforced only on operations marked with authctx.Protected; all
// other operations (login, register, GET /rss/{name}, healthz, docs) pass
// through untouched.
func newAuthMiddleware(api huma.API, app *pb.PocketBase, logger *slog.Logger) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if !requiresAuth(ctx.Operation()) {
			next(ctx)

			return
		}

		token := bearerToken(ctx.Header("Authorization"))
		if token == "" {
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "missing or malformed Authorization header")

			return
		}

		record, err := app.FindAuthRecordByToken(token)
		if err != nil || record == nil {
			logger.WarnContext(ctx.Context(), "rejected request with invalid auth token", slog.Any("error", err))
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "invalid or expired token")

			return
		}

		principal := &authctx.Principal{
			Token:       token,
			UserID:      record.Id,
			Email:       record.Email(),
			Name:        record.GetString("name"),
			IsSuperUser: record.IsSuperuser(),
			IsVerified:  record.Verified(),
		}

		// Override the underlying request context so the principal is available
		// to the handler (and anything it calls) via authctx.FromContext.
		next(huma.WithContext(ctx, authctx.WithPrincipal(ctx.Context(), principal)))
	}
}

// requiresAuth reports whether the operation opted into bearer auth via
// authctx.Protected.
func requiresAuth(op *huma.Operation) bool {
	if op == nil {
		return false
	}

	for _, scheme := range op.Security {
		if _, ok := scheme[authctx.BearerAuthScheme]; ok {
			return true
		}
	}

	return false
}

// bearerToken extracts the token from an "Authorization: Bearer <token>"
// header, returning "" when the header is absent or malformed.
func bearerToken(header string) string {
	if len(header) <= len(bearerPrefix) || !strings.EqualFold(header[:len(bearerPrefix)], bearerPrefix) {
		return ""
	}

	return strings.TrimSpace(header[len(bearerPrefix):])
}
