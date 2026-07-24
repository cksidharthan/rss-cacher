package feeds

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/feedfetch"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

type CreateFeedRequest struct {
	Body CreateFeedRequestBody
}

type CreateFeedRequestBody struct {
	Name    string `json:"name" doc:"unique URL-safe slug this feed will be served under, i.e. GET /rss/{name}" pattern:"^[a-z0-9]([a-z0-9-]*[a-z0-9])?$" minLength:"1" maxLength:"128"`
	FeedURL string `json:"feed_url" doc:"the URL of the RSS feed to cache" format:"uri" required:"true"`
	// Validate controls whether feed_url is fetched and checked before being
	// saved. Left unset, it defaults to true. Set it to false to register the
	// feed immediately and let the background scheduler perform (and record)
	// the first validation on its next cycle.
	Validate *bool `json:"validate,omitempty" doc:"fetch and validate feed_url before saving (default true)"`
}

type CreateFeedResponse struct {
	Body CreateFeedResponseBody
}

type CreateFeedResponseBody struct {
	Feed Feed `json:"feed"`
}

func (c *Controller) handleCreateFeed(ctx context.Context, request *CreateFeedRequest) (*CreateFeedResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	name := request.Body.Name
	feedURL := request.Body.FeedURL
	validate := request.Body.Validate == nil || *request.Body.Validate

	otel.SetTag(otelContext, "feed.name", name)
	otel.SetTag(otelContext, "feed.url", feedURL)

	existing, err := c.pb.FindFirstRecordByData(db.FeedsCollection, "name", name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.logger.ErrorContext(otelContext, "error checking for existing feed name", slog.String("name", name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error adding feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	if existing != nil {
		c.logger.WarnContext(otelContext, "feed name already exists", slog.String("name", name))

		return nil, huma.Error409Conflict(fmt.Sprintf("a feed named %q already exists", name))
	}

	record, err := c.createFeedRecord(otelContext, name, feedURL, validate)
	if err != nil {
		if fetchErr, ok := errors.AsType[*feedFetchFailedError](err); ok {
			c.logger.WarnContext(otelContext, "feed validation failed", slog.String("name", name), slog.String("feed_url", feedURL), slog.Any("error", err))

			return nil, huma.Error400BadRequest(fmt.Sprintf("feed_url does not serve a valid RSS or Atom feed: %s", fetchErr.Unwrap()))
		}

		c.logger.ErrorContext(otelContext, "error saving feed record in database", slog.String("name", name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error adding feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	otel.SetTag(otelContext, "feed.id", record.Id)

	c.logger.InfoContext(otelContext, "feed added", slog.String("feed", record.Id), slog.String("name", name), slog.Bool("validated", validate))

	return &CreateFeedResponse{
		Body: CreateFeedResponseBody{
			Feed: recordToFeed(record),
		},
	}, nil
}

// feedFetchFailedError wraps a feedfetch.Fetch failure so callers of
// createFeedRecord can distinguish "feed_url isn't reachable/valid" (a 400,
// the caller's fault) from an infrastructure error further down (a 500).
type feedFetchFailedError struct {
	err error
}

func (e *feedFetchFailedError) Error() string { return e.err.Error() }
func (e *feedFetchFailedError) Unwrap() error { return e.err }

// createFeedRecord builds and saves a new feeds record for name/feedURL.
// When validate is true, feedURL is fetched and validated first and the
// record is seeded with that content; a failure at that step is returned as
// a *feedFetchFailedError. When validate is false, the record is saved
// immediately with last_status "pending" - the scheduler performs (and
// records) the first real validation on its next cycle.
//
// Shared by the single-feed create handler and OPML import so both go
// through identical validate/save semantics.
func (c *Controller) createFeedRecord(ctx context.Context, name, feedURL string, validate bool) (*core.Record, error) {
	var result *feedfetch.Result

	if validate {
		fetched, err := feedfetch.Fetch(ctx, c.cfg, feedURL)
		if err != nil {
			return nil, &feedFetchFailedError{err: err}
		}

		result = fetched
	}

	feedsCollection, err := c.pb.FindCollectionByNameOrId(db.FeedsCollection)
	if err != nil {
		return nil, fmt.Errorf("feeds collection not found: %w", err)
	}

	record := core.NewRecord(feedsCollection)
	record.Set("name", name)
	record.Set("feed_url", feedURL)
	record.Set("is_active", true)
	record.Set("consecutive_failures", 0)

	if result != nil {
		now := types.NowDateTime()
		record.Set("last_status", db.FetchStatusSuccess)
		record.Set("last_fetched_at", now)
		record.Set("last_success_at", now)
		record.Set("is_valid", true)
		record.Set("validated_at", now)
		record.Set("content", string(result.Content))
		record.Set("content_type", result.ContentType)
	} else {
		record.Set("last_status", db.FetchStatusPending)
		record.Set("is_valid", false)
	}

	if err := c.pb.Save(record); err != nil {
		return nil, fmt.Errorf("error saving feed record: %w", err)
	}

	return record, nil
}
