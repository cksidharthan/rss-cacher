package feeds

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
)

type GetFeedRequest struct {
	Name string `path:"name" doc:"the feed's unique slug"`
}

type GetFeedResponse struct {
	Body GetFeedResponseBody
}

type GetFeedResponseBody struct {
	Feed Feed `json:"feed"`
}

func (c *Controller) handleGetFeed(ctx context.Context, request *GetFeedRequest) (*GetFeedResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	otel.SetTag(otelContext, "feed.name", request.Name)

	record, err := c.pb.FindFirstRecordByData(db.FeedsCollection, "name", request.Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error404NotFound(fmt.Sprintf("no feed named %q", request.Name))
		}

		c.logger.ErrorContext(otelContext, "error fetching feed", slog.String("name", request.Name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error fetching feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	otel.SetTag(otelContext, "feed.id", record.Id)

	c.logger.DebugContext(otelContext, "feed fetched", slog.String("feed", record.Id), slog.String("name", request.Name))

	return &GetFeedResponse{
		Body: GetFeedResponseBody{Feed: recordToFeed(record)},
	}, nil
}
