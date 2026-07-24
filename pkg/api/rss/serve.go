package rss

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

type ServeFeedRequest struct {
	Name string `path:"name" doc:"the feed's unique slug"`
}

type ServeFeedResponse struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func (c *Controller) handleServeFeed(ctx context.Context, request *ServeFeedRequest) (*ServeFeedResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	record, err := c.pb.FindFirstRecordByData(db.FeedsCollection, "name", request.Name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error404NotFound(fmt.Sprintf("no feed named %q", request.Name))
		}

		c.logger.ErrorContext(otelContext, "error fetching feed", slog.String("name", request.Name), slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error serving feed. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	if !record.GetBool("is_active") {
		return nil, huma.Error404NotFound(fmt.Sprintf("no feed named %q", request.Name))
	}

	content := record.GetString("content")
	if content == "" {
		return nil, huma.Error503ServiceUnavailable(fmt.Sprintf("feed %q has not been fetched successfully yet", request.Name))
	}

	contentType := record.GetString("content_type")
	if contentType == "" {
		contentType = "application/rss+xml; charset=utf-8"
	}

	return &ServeFeedResponse{
		ContentType:  contentType,
		CacheControl: "no-cache",
		Body:         []byte(content),
	}, nil
}
