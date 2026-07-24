package feeds

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
	"go.opentelemetry.io/otel/attribute"
)

type ListFeedsRequest struct{}

type ListFeedsResponse struct {
	Body ListFeedsResponseBody
}

type ListFeedsResponseBody struct {
	Feeds []Feed `json:"feeds"`
}

func (c *Controller) handleListFeeds(ctx context.Context, request *ListFeedsRequest) (*ListFeedsResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	records, err := c.pb.FindRecordsByFilter(db.FeedsCollection, "", "-created", 0, 0)
	if err != nil {
		c.logger.ErrorContext(otelContext, "error listing feeds", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error listing feeds. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	feeds := make([]Feed, 0, len(records))
	for _, record := range records {
		feeds = append(feeds, recordToFeed(record))
	}

	span.SetAttributes(attribute.Int("feeds.count", len(feeds)))
	c.logger.DebugContext(otelContext, "feeds listed", slog.Int("count", len(feeds)))

	return &ListFeedsResponse{
		Body: ListFeedsResponseBody{Feeds: feeds},
	}, nil
}
