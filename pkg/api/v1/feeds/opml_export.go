package feeds

import (
	"context"
	"encoding/xml"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/danielgtaylor/huma/v2"
)

type ExportOPMLRequest struct{}

type ExportOPMLResponse struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

func (c *Controller) handleExportOPML(ctx context.Context, _ *ExportOPMLRequest) (*ExportOPMLResponse, error) {
	otelContext, span := otel.StartNewSpan(ctx)
	defer span.End()

	records, err := c.pb.FindRecordsByFilter(db.FeedsCollection, "", "+name", 0, 0)
	if err != nil {
		c.logger.ErrorContext(otelContext, "error listing feeds for opml export", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error exporting feeds. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	doc := opmlDocument{
		Version: "2.0",
		Head:    opmlHead{Title: "rss-cacher feeds"},
	}

	for _, record := range records {
		name := record.GetString("name")
		doc.Body.Outlines = append(doc.Body.Outlines, opmlOutline{
			Text:   name,
			Title:  name,
			Type:   "rss",
			XMLURL: record.GetString("feed_url"),
		})
	}

	marshaled, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		c.logger.ErrorContext(otelContext, "error marshaling opml document", slog.Any("error", err))

		return nil, huma.Error500InternalServerError(fmt.Sprintf("error exporting feeds. please contact sysadmin with this id: %s", otel.GetTraceID(otelContext)))
	}

	body := append([]byte(xml.Header), marshaled...)

	c.logger.InfoContext(otelContext, "opml export completed", slog.Int("count", len(records)))

	return &ExportOPMLResponse{
		ContentType:        "text/x-opml; charset=utf-8",
		ContentDisposition: `attachment; filename="rss-cacher-feeds.opml"`,
		Body:               body,
	}, nil
}
