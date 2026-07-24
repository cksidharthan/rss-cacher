// Package feeds implements the feed-management API: registering a feed URL
// under a unique name, listing/inspecting configured feeds, and removing
// them. The public serving endpoint (GET /rss/{name}) lives in pkg/api/rss.
package feeds

import (
	"log/slog"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/authctx"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/danielgtaylor/huma/v2"
	pb "github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
)

type Controller struct {
	logger *slog.Logger
	cfg    *config.Config
	pb     *pb.PocketBase
}

func New(logger *slog.Logger, cfg *config.Config, pbApp *pb.PocketBase) *Controller {
	return &Controller{
		logger: logger,
		cfg:    cfg,
		pb:     pbApp,
	}
}

func (c *Controller) Register(api huma.API) {
	huma.Post(api, "/feeds", c.handleCreateFeed, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Add Feed"
		o.Tags = []string{"Feed"}
		o.Description = "Validates that feed_url serves a well-formed RSS feed, fetches it once, and registers it to be served at /rss/{name} and kept fresh by the background scheduler."
	})
	huma.Get(api, "/feeds", c.handleListFeeds, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "List Feeds"
		o.Tags = []string{"Feed"}
		o.Description = "Lists every configured feed and its current fetch status."
	})
	huma.Get(api, "/feeds/{name}", c.handleGetFeed, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Get Feed"
		o.Tags = []string{"Feed"}
		o.Description = "Returns a single configured feed and its current fetch status."
	})
	huma.Delete(api, "/feeds/{name}", c.handleDeleteFeed, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Delete Feed"
		o.Tags = []string{"Feed"}
		o.Description = "Removes a configured feed. The background scheduler stops refreshing it and /rss/{name} starts returning 404."
	})
	huma.Get(api, "/opml/export", c.handleExportOPML, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Export OPML"
		o.Tags = []string{"Feed"}
		o.Description = "Exports every configured feed as an OPML document."
	})
	huma.Post(api, "/opml/import", c.handleImportOPML, authctx.Protected, func(o *huma.Operation) {
		o.Summary = "Import OPML"
		o.Tags = []string{"Feed"}
		o.Description = "Adds every feed referenced by an OPML document's <outline xmlUrl=...> entries. Feeds already tracked (by feed_url) are skipped; names are derived from each outline's title/text, deduplicated against existing feeds."
	})
}

// Feed is the API representation of a configured feed, shared across the
// create/list/get responses. It intentionally omits the cached content
// itself - that's only ever served raw, via GET /rss/{name}.
type Feed struct {
	ID                  string `json:"id"`
	Name                string `json:"name" doc:"the unique slug this feed is served under"`
	FeedURL             string `json:"feed_url" doc:"the upstream RSS feed URL"`
	RSSPath             string `json:"rss_path" doc:"the path this feed's cached content is served from"`
	IsActive            bool   `json:"is_active"`
	LastStatus          string `json:"last_status,omitempty" doc:"pending, success, or error"`
	LastError           string `json:"last_error,omitempty"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	LastFetchedAt       string `json:"last_fetched_at,omitempty" doc:"RFC 3339 timestamp of the most recent fetch attempt, successful or not"`
	LastSuccessAt       string `json:"last_success_at,omitempty" doc:"RFC 3339 timestamp of the most recent successful fetch"`
	IsValid             bool   `json:"is_valid" doc:"whether the most recently completed validation found feed_url to serve a real RSS/Atom document"`
	ValidatedAt         string `json:"validated_at,omitempty" doc:"RFC 3339 timestamp of the most recent validation outcome"`
}

// recordToFeed projects a feeds collection record into its API
// representation, omitting the (potentially large) cached content field.
func recordToFeed(record *core.Record) Feed {
	feed := Feed{
		ID:                  record.Id,
		Name:                record.GetString("name"),
		FeedURL:             record.GetString("feed_url"),
		RSSPath:             "/rss/" + record.GetString("name"),
		IsActive:            record.GetBool("is_active"),
		LastStatus:          record.GetString("last_status"),
		LastError:           record.GetString("last_error"),
		ConsecutiveFailures: record.GetInt("consecutive_failures"),
		IsValid:             record.GetBool("is_valid"),
	}

	if lastFetchedAt := record.GetDateTime("last_fetched_at"); !lastFetchedAt.IsZero() {
		feed.LastFetchedAt = lastFetchedAt.Time().UTC().Format(time.RFC3339)
	}

	if lastSuccessAt := record.GetDateTime("last_success_at"); !lastSuccessAt.IsZero() {
		feed.LastSuccessAt = lastSuccessAt.Time().UTC().Format(time.RFC3339)
	}

	if validatedAt := record.GetDateTime("validated_at"); !validatedAt.IsZero() {
		feed.ValidatedAt = validatedAt.Time().UTC().Format(time.RFC3339)
	}

	return feed
}
