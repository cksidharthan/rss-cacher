package migrations

import (
	"github.com/cksidharthan/rss-cacher/db"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(func(app core.App) error {
		collection := core.NewBaseCollection(db.FeedsCollection)
		collection.Fields.Add(
			// name is the URL-safe slug the feed is served under: <host>/rss/<name>.
			&core.TextField{Name: "name", Required: true, Min: 1, Max: 128, Pattern: `^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`},
			&core.TextField{Name: "feed_url", Required: true, Max: 2048},
			&core.BoolField{Name: "is_active"},
			&core.SelectField{
				Name:      "last_status",
				MaxSelect: 1,
				Values:    db.FetchStatuses,
			},
			&core.TextField{Name: "last_error", Max: 2000},
			&core.NumberField{Name: "consecutive_failures"},
			&core.DateField{Name: "last_fetched_at"},
			&core.DateField{Name: "last_success_at"},
			// content holds the raw bytes of the last successfully fetched feed,
			// served as-is by GET /rss/{name}. 5,000,000 chars comfortably covers
			// any real-world RSS feed while still bounding worst-case row size.
			&core.TextField{Name: "content", Max: 5_000_000},
			&core.TextField{Name: "content_type", Max: 128},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)

		// A feed's name is what it is served under, so it must be unique.
		collection.AddIndex("idx_feeds_name", true, "name", "")

		return app.Save(collection)
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId(db.FeedsCollection)
		if err != nil {
			return err
		}

		return app.Delete(collection)
	})
}
