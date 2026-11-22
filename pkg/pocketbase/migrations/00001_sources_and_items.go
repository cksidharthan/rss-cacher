package migrations

import (
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(func(app core.App) error {
		sources := core.NewBaseCollection(db.SourcesCollection)
		sources.Fields.Add(
			&core.TextField{Name: "name", Required: true, Max: 255},
			&core.TextField{Name: "slug", Required: true, Max: 128},
			&core.SelectField{Name: "category", Required: true, MaxSelect: 1, Values: db.Categories},
			// what the user entered: a feed url, a channel, playlist or handle, or a subreddit
			&core.TextField{Name: "target", Required: true, Max: 512},
			// the address that is fetched, when it is not the target, like the feed of a youtube channel
			&core.TextField{Name: "resolved_url", Max: 512},
			&core.TextField{Name: "site_url", Max: 512},
			&core.TextField{Name: "icon_url", Max: 512},
			&core.EditorField{Name: "description"},
			&core.BoolField{Name: "active"},
			// whether the feed address needs the token
			&core.BoolField{Name: "auth_required"},
			&core.TextField{Name: "token", Required: true, Max: 128},
			&core.DateField{Name: "last_fetched_at"},
			&core.DateField{Name: "last_success_at"},
			&core.TextField{Name: "last_error", Max: 1024},
			&core.NumberField{Name: "failures", OnlyInt: true},
			// validators of the conditional get of the last fetch
			&core.TextField{Name: "etag", Max: 512},
			&core.TextField{Name: "last_modified", Max: 128},
			&core.AutodateField{Name: "created", OnCreate: true},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		sources.AddIndex("idx_sources_slug", true, "slug", "")

		if err := app.Save(sources); err != nil {
			return err
		}

		items := core.NewBaseCollection(db.ItemsCollection)
		items.Fields.Add(
			&core.RelationField{Name: "source", Required: true, CollectionId: sources.Id, CascadeDelete: true, MaxSelect: 1},
			// stable id of the item in its source, falls back to its url
			&core.TextField{Name: "guid", Required: true, Max: 1024},
			&core.TextField{Name: "title", Max: 1024},
			&core.TextField{Name: "url", Max: 2048},
			&core.TextField{Name: "author", Max: 255},
			// the text of the item without markup, and the sanitized html
			&core.EditorField{Name: "summary"},
			&core.EditorField{Name: "content_html"},
			// lists of {url, alt}, {url, title} and {url, type, length}
			&core.JSONField{Name: "images", MaxSize: 1 << 20},
			&core.JSONField{Name: "links", MaxSize: 1 << 20},
			&core.JSONField{Name: "media", MaxSize: 1 << 20},
			// what the source gave that has no field of its own, like the score of a reddit post
			&core.JSONField{Name: "extra", MaxSize: 1 << 20},
			&core.DateField{Name: "published_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
		)
		items.AddIndex("idx_items_source_guid", true, "source, guid", "")
		items.AddIndex("idx_items_source_published", false, "source, published_at", "")

		return app.Save(items)
	}, func(app core.App) error {
		for _, name := range []string{db.ItemsCollection, db.SourcesCollection} {
			collection, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}

			if err := app.Delete(collection); err != nil {
				return err
			}
		}

		return nil
	})
}
