package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
	"github.com/pocketbase/pocketbase/core"
	"go.opentelemetry.io/otel/attribute"
)

type RegisterRequest struct {
	Body RegisterRequestBody
}

type RegisterRequestBody struct {
	Name     string `json:"name" doc:"name of the user"`
	Username string `json:"username" doc:"email of the user" minLength:"1" maxLength:"255" format:"email"`
	Password string `json:"password" doc:"password of the user" minLength:"8" maxLength:"80"`
}

type RegisterResponse struct {
	Body RegisterResponseBody
}

type RegisterResponseBody struct {
	Token string `json:"token" doc:"auth token of the session created after a successful registration"`
	User  User   `json:"user" doc:"details of the registered user"`
}

func (c *Controller) handleRegister(ctx context.Context, request *RegisterRequest) (*RegisterResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	span.SetAttributes(attribute.String("user", request.Body.Username))

	existingUserRecord, err := c.pb.FindAuthRecordByEmail(db.UsersCollection, request.Body.Username)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.logger.ErrorContext(otelContext, "error occurred while trying to register. please retry or contact the administrator", slog.Any("error", err))

		return nil, huma.Error500InternalServerError("error occurred while trying to register. please retry or contact the administrator")
	}

	if existingUserRecord != nil {
		return nil, huma.Error409Conflict("an account with this email already exists. please login")
	}

	usersCollection, err := c.pb.FindCollectionByNameOrId(db.UsersCollection)
	if err != nil {
		c.logger.ErrorContext(otelContext, "error getting users collection from database", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error occurred inside the application. please contact the sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	userRecord := core.NewRecord(usersCollection)
	userRecord.SetEmail(request.Body.Username)
	userRecord.SetPassword(request.Body.Password)
	userRecord.Set("name", request.Body.Name)

	if err = c.pb.Save(userRecord); err != nil {
		c.logger.ErrorContext(otelContext, "error saving user record in database", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error occurred inside the application. please contact the sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	token, err := userRecord.NewAuthToken()
	if err != nil {
		c.logger.ErrorContext(otelContext, "error issuing new auth token for the user", slog.String("user", userRecord.Id), slog.Any("error", err))

		return nil, huma.Error500InternalServerError("error issuing new auth token for the user")
	}

	c.logger.InfoContext(otelContext, "user registered", slog.String("user", userRecord.Id))

	return &RegisterResponse{
		Body: RegisterResponseBody{
			Token: token,
			User: User{
				ID:          userRecord.Id,
				Name:        userRecord.GetString("name"),
				Email:       userRecord.Email(),
				IsSuperUser: userRecord.IsSuperuser(),
				IsVerified:  userRecord.Verified(),
			},
		},
	}, nil
}
