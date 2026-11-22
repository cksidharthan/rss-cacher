package migrations

import (
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(func(app core.App) error {
		users, err := app.FindCollectionByNameOrId(db.UsersCollection)
		if err != nil {
			return err
		}

		users.Fields.Add(&core.BoolField{Name: "is_admin"})
		// the accounts are made and read by the application only, so nobody can make themselves an admin through the
		// API of pocketbase
		users.ListRule, users.ViewRule, users.CreateRule, users.UpdateRule, users.DeleteRule = nil, nil, nil, nil, nil

		if err := app.Save(users); err != nil {
			return err
		}

		settings := core.NewBaseCollection(db.SettingsCollection)
		settings.Fields.Add(
			&core.TextField{Name: "key", Required: true, Max: 128},
			// the value of a secret is sealed, see the secrets package
			&core.TextField{Name: "value", Max: 4096},
			&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
		)
		settings.AddIndex("idx_settings_key", true, "key", "")

		if err := app.Save(settings); err != nil {
			return err
		}

		// an installation from before the admin: the first account is the admin. With no accounts yet, the first one to
		// register becomes the admin.
		first, err := app.FindRecordsByFilter(db.UsersCollection, "id != ''", "+created", 1, 0)
		if err != nil {
			return err
		}

		if len(first) == 0 {
			return nil
		}

		first[0].Set("is_admin", true)

		return app.Save(first[0])
	}, func(app core.App) error {
		settings, err := app.FindCollectionByNameOrId(db.SettingsCollection)
		if err != nil {
			return err
		}

		return app.Delete(settings)
	})
}
