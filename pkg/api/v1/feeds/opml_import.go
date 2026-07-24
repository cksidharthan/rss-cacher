package feeds

import (
	"context"
	"encoding/xml"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
	"go.opentelemetry.io/otel/attribute"
)

type ImportOPMLRequest struct {
	Body ImportOPMLRequestBody
}

type ImportOPMLRequestBody struct {
	OPML string `json:"opml" doc:"raw OPML XML document content" required:"true"`
	// Validate controls whether each imported feed is fetched and checked
	// before being saved. Left unset, it defaults to true. Importing a large
	// OPML file is fetched sequentially, so setting this to false makes bulk
	// imports return immediately and leaves validation to the background
	// scheduler.
	Validate *bool `json:"validate,omitempty" doc:"fetch and validate each feed before saving (default true)"`
}

type ImportOPMLResponse struct {
	Body ImportOPMLResponseBody
}

type OPMLImportOutcome struct {
	FeedURL string `json:"feed_url"`
	Reason  string `json:"reason"`
}

type ImportOPMLResponseBody struct {
	Imported []Feed              `json:"imported"`
	Skipped  []OPMLImportOutcome `json:"skipped" doc:"feeds already tracked under another name"`
	Failed   []OPMLImportOutcome `json:"failed" doc:"feeds that failed validation or saving"`
}

func (c *Controller) handleImportOPML(ctx context.Context, request *ImportOPMLRequest) (*ImportOPMLResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	validate := request.Body.Validate == nil || *request.Body.Validate

	var doc opmlDocument
	if err := xml.Unmarshal([]byte(request.Body.OPML), &doc); err != nil {
		return nil, huma.Error400BadRequest(fmt.Sprintf("invalid OPML document: %s", err))
	}

	outlines := flattenOutlines(doc.Body.Outlines)
	if len(outlines) == 0 {
		return nil, huma.Error400BadRequest("OPML document has no <outline> entries with an xmlUrl attribute")
	}

	existingRecords, err := c.pb.FindRecordsByFilter(db.FeedsCollection, "", "", 0, 0)
	if err != nil {
		c.logger.ErrorContext(otelContext, "error listing existing feeds for opml import", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error importing feeds. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	usedNames := make(map[string]bool, len(existingRecords))
	existingURLs := make(map[string]string, len(existingRecords)) // feed_url -> name

	for _, record := range existingRecords {
		usedNames[record.GetString("name")] = true
		existingURLs[record.GetString("feed_url")] = record.GetString("name")
	}

	response := ImportOPMLResponseBody{}

	for _, outline := range outlines {
		if existingName, ok := existingURLs[outline.xmlURL]; ok {
			response.Skipped = append(response.Skipped, OPMLImportOutcome{
				FeedURL: outline.xmlURL,
				Reason:  fmt.Sprintf("already tracked as %q", existingName),
			})

			continue
		}

		name := uniqueSlug(candidateName(outline), usedNames)
		usedNames[name] = true

		record, err := c.createFeedRecord(otelContext, name, outline.xmlURL, validate)
		if err != nil {
			c.logger.WarnContext(otelContext, "opml import: feed failed", slog.String("name", name), slog.String("feed_url", outline.xmlURL), slog.Any("error", err))

			response.Failed = append(response.Failed, OPMLImportOutcome{FeedURL: outline.xmlURL, Reason: err.Error()})

			continue
		}

		existingURLs[outline.xmlURL] = name
		response.Imported = append(response.Imported, recordToFeed(record))

		c.logger.InfoContext(otelContext, "opml import: feed added", slog.String("feed", record.Id), slog.String("name", name), slog.String("feed_url", outline.xmlURL))
	}

	span.SetAttributes(
		attribute.Int("opml.imported", len(response.Imported)),
		attribute.Int("opml.skipped", len(response.Skipped)),
		attribute.Int("opml.failed", len(response.Failed)),
	)

	c.logger.InfoContext(otelContext, "opml import completed",
		slog.Int("imported", len(response.Imported)),
		slog.Int("skipped", len(response.Skipped)),
		slog.Int("failed", len(response.Failed)),
	)

	return &ImportOPMLResponse{Body: response}, nil
}
