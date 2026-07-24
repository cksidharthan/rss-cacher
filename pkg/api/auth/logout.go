package auth

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/pkg/authctx"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
)

// LogoutRequest carries no body; the session token is taken from the
// "Authorization: Bearer <token>" header and validated by the auth middleware.
type LogoutRequest struct{}

type LogoutResponse struct {
	Body struct{}
}

func (c *Controller) handleLogout(ctx context.Context, _ *LogoutRequest) (*LogoutResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	// The middleware already validated the token and populated the principal,
	// so a missing token here is an internal wiring error rather than a client one.
	token := authctx.Token(otelContext)
	if token == "" {
		c.logger.ErrorContext(otelContext, "logout reached handler without an authenticated token")

		return nil, huma.Error401Unauthorized("invalid token")
	}

	record, err := c.pb.FindAuthRecordByToken(token)
	if err != nil || record == nil {
		c.logger.ErrorContext(otelContext, "error finding the auth record", slog.Any("error", err))

		return nil, huma.Error401Unauthorized("invalid token")
	}

	// pocketbase has no logout primitive, so refreshing the token key
	// invalidates every previously issued token for this user.
	record.RefreshTokenKey()

	if err = c.pb.Save(record); err != nil {
		c.logger.ErrorContext(otelContext, "error logging out user", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error occurred during logout. try again or contact system administrator: %s", otel.GetTraceID(otelContext)))
	}

	c.logger.InfoContext(otelContext, "user logged out", slog.String("user", record.Id))

	return &LogoutResponse{}, nil
}
