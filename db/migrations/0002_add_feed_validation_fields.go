package migrations

import (
	"github.com/cksidharthan/rss-cacher/db"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId(db.FeedsCollection)
		if err != nil {
			return err
		}

		collection.Fields.Add(
			// is_valid reflects the most recent definitive validation outcome:
			// a response was received and its body either was or wasn't a real
			// RSS/Atom feed. It deliberately does not flip on a transient
			// network failure alone - see pkg/scheduler.fetchOnce.
			&core.BoolField{Name: "is_valid"},
			&core.DateField{Name: "validated_at"},
		)

		return app.Save(collection)
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId(db.FeedsCollection)
		if err != nil {
			return err
		}

		collection.Fields.RemoveByName("is_valid")
		collection.Fields.RemoveByName("validated_at")

		return app.Save(collection)
	})
}
