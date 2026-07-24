package auth

import (
	"context"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
)

type LoginRequest struct {
	Body LoginRequestBody
}

type LoginRequestBody struct {
	Username string `json:"username" doc:"email of the user" minLength:"1" maxLength:"255" format:"email"`
	Password string `json:"password" doc:"password of the user" minLength:"8" maxLength:"80"`
}

type LoginResponse struct {
	Body LoginResponseBody
}

type LoginResponseBody struct {
	Token string `json:"token" doc:"auth token of the session created after a successful login"`
	User  User   `json:"user" doc:"details of the logged in user"`
}

func (c *Controller) handleLogin(ctx context.Context, request *LoginRequest) (*LoginResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	record, err := c.pb.FindAuthRecordByEmail(db.UsersCollection, request.Body.Username)
	// Keep the response identical for unknown email and wrong password to avoid
	// leaking which emails are registered.
	if err != nil || record == nil || !record.ValidatePassword(request.Body.Password) {
		c.logger.WarnContext(otelContext, "rejected login with invalid email or password")

		return nil, huma.Error401Unauthorized("invalid email or password")
	}

	token, err := record.NewAuthToken()
	if err != nil {
		c.logger.ErrorContext(otelContext, "error issuing new auth token for the user", slog.String("user", record.Id), slog.Any("error", err))

		return nil, huma.Error500InternalServerError("error issuing new auth token for the user")
	}

	c.logger.InfoContext(otelContext, "user logged in", slog.String("user", record.Id))

	return &LoginResponse{
		Body: LoginResponseBody{
			Token: token,
			User: User{
				ID:          record.Id,
				Name:        record.GetString("name"),
				Email:       record.Email(),
				IsSuperUser: record.IsSuperuser(),
				IsVerified:  record.Verified(),
			},
		},
	}, nil
}
