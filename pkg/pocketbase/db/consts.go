package db

const (
	UsersCollection    = "users"
	SourcesCollection  = "sources"
	ItemsCollection    = "items"
	SettingsCollection = "settings"
)

type Category = string

const (
	CategoryRSS     Category = "rss"
	CategoryYoutube Category = "youtube"
	CategoryReddit  Category = "reddit"
)

// Categories is the list of the kinds of sources, the single source of truth for the migration, the ui and the
// scheduler.
var Categories = []string{CategoryYoutube, CategoryRSS, CategoryReddit}
