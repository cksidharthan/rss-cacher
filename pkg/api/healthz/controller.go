package healthz

import (
	"log/slog"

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
	huma.Get(api, "/healthz", c.handle, func(o *huma.Operation) {
		o.Summary = "Health"
		o.Tags = []string{"Health"}
		o.Description = "This endpoint does health check"
	})
	huma.Head(api, "/healthz", c.handle, func(o *huma.Operation) {
		o.Summary = "Health"
		o.Tags = []string{"Health"}
		o.Description = "this endpoint for health probes to see if the application is up and running"
	})
}
