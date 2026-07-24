// Package auth implements account registration and session management
// (register/login/logout) against pocketbase's built-in users auth
// collection. A valid session token is what authctx.Protected requires on
// the feed-management endpoints.
package auth

import (
	"log/slog"

	"github.com/cksidharthan/rss-cacher/pkg/authctx"
	"github.com/danielgtaylor/huma/v2"
	pb "github.com/pocketbase/pocketbase"
)

type Controller struct {
	logger *slog.Logger
	pb     *pb.PocketBase
}

func New(logger *slog.Logger, pbApp *pb.PocketBase) *Controller {
	return &Controller{
		logger: logger,
		pb:     pbApp,
	}
}

func (c *Controller) Register(api huma.API) {
	huma.Post(api, "/login", c.handleLogin, func(o *huma.Operation) {
		o.Summary = "Login"
		o.Tags = append(o.Tags, "Auth")
		o.Description = "Authenticates a user and responds with a token to access the other endpoints of the application."
	})
	huma.Post(api, "/register", c.handleRegister, func(o *huma.Operation) {
		o.Summary = "Register"
		o.Tags = append(o.Tags, "Auth")
		o.Description = "Creates a new user and responds with a token to access the other endpoints of the application."
	})
	huma.Post(api, "/logout", c.handleLogout, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Logout"
		o.Tags = append(o.Tags, "Auth")
		o.Description = "Invalidates the current session token."
	})
}

// User is the API representation of an authenticated user, shared across the
// login/register responses.
type User struct {
	ID          string `json:"id" doc:"unique id of the user"`
	Name        string `json:"name" doc:"name of the user"`
	Email       string `json:"email" doc:"email of the user"`
	IsSuperUser bool   `json:"is_super_user" doc:"whether the user is a super user (admin)"`
	IsVerified  bool   `json:"is_verified" doc:"whether the user's email has been verified"`
}
