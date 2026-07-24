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

type DeleteFeedRequest struct {
	Name string `path:"name" doc:"the feed's unique slug"`
}

type DeleteFeedResponse struct {
	Body struct{}
}

func (c *Controller) handleDeleteFeed(ctx context.Context, request *DeleteFeedRequest) (*DeleteFeedResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	otel.SetTag(otelContext, "feed.name", request.Name)

	record, err := c.pb.FindFirstRecordByData(db.FeedsCollection, "name", request.Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error404NotFound(fmt.Sprintf("no feed named %q", request.Name))
		}

		c.logger.ErrorContext(otelContext, "error fetching feed for deletion", slog.String("name", request.Name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error deleting feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	otel.SetTag(otelContext, "feed.id", record.Id)

	if err := c.pb.Delete(record); err != nil {
		c.logger.ErrorContext(otelContext, "error deleting feed", slog.String("feed", record.Id), slog.String("name", request.Name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error deleting feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	c.logger.InfoContext(otelContext, "feed deleted", slog.String("feed", record.Id), slog.String("name", request.Name))

	return &DeleteFeedResponse{}, nil
}
