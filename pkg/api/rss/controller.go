// Package rss implements the public feed-serving endpoint: GET /rss/{name}
// replays the last successfully cached fetch for a configured feed.
package rss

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
	huma.Get(api, "/rss/{name}", c.handleServeFeed, func(o *huma.Operation) {
		o.Summary = "Serve Cached Feed"
		o.Tags = []string{"RSS"}
		o.Description = "Returns the last successfully fetched content for the named feed, byte-for-byte as originally received from the upstream server."
	})
}
