package pages

import (
	"fmt"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/cksidharthan/rss-cacher/pkg/settings"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

// SourceView is a source as the page shows it.
type SourceView struct {
	store.Source
	ItemCount int64
	// FeedURL is the address to put in the rss reader, with the token when the feed needs it
	FeedURL string
	// Interval is how often the source is polled, like "30m"
	Interval string
}

// CategoryGroup is the sources of a category.
type CategoryGroup struct {
	Category string
	Sources  []SourceView
}

// HomeData is what the home page shows.
type HomeData struct {
	Groups          []CategoryGroup
	AuthDefault     bool
	RedditAvailable bool
}

// SettingsData is what the settings page shows.
type SettingsData struct {
	Reddit           settings.RedditStatus
	RegistrationOpen bool
}

// ItemsData is what the page of a source shows.
type ItemsData struct {
	Source SourceView
	Items  []store.Item
}

// CategoryLabel is the name of a category for a person.
func CategoryLabel(category string) string {
	switch category {
	case db.CategoryYoutube:
		return "YouTube"
	case db.CategoryReddit:
		return "Reddit"
	case db.CategoryRSS:
		return "RSS"
	default:
		return category
	}
}

// ago is how long ago a time was, in a few words.
func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}

	d := time.Since(t)

	switch {
	case d < 10*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return t.Format("2 Jan 2006")
	}
}

// statusLabel and statusClass are the state of a source in a chip.
func statusLabel(s store.Source) string {
	switch {
	case !s.Active:
		return "Paused"
	case s.LastError != "":
		return "Failing"
	case s.LastSuccessAt.IsZero():
		return "Waiting for first fetch"
	default:
		return "Healthy"
	}
}

func statusClass(s store.Source) string {
	base := "inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium "

	switch {
	case !s.Active:
		return base + "bg-slate-100 text-slate-600"
	case s.LastError != "":
		return base + "bg-red-50 text-red-700"
	case s.LastSuccessAt.IsZero():
		return base + "bg-amber-50 text-amber-700"
	default:
		return base + "bg-emerald-50 text-emerald-700"
	}
}

func cardID(id string) string { return "source-" + id }

func feedInputID(id string) string { return "feed-" + id }

type settingsRedditStatus = settings.RedditStatus

func redditChipLabel(s settings.RedditStatus) string {
	switch s.Source {
	case "ui":
		return "Saved in settings"
	case "environment":
		return "From the environment"
	default:
		return "Not set up"
	}
}

func redditChipClass(s settings.RedditStatus) string {
	base := "inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium "
	if s.Configured {
		return base + "bg-emerald-50 text-emerald-700"
	}

	return base + "bg-amber-50 text-amber-700"
}

func secretPlaceholder(s settings.RedditStatus) string {
	switch s.Source {
	case "ui":
		return "Saved, leave empty to keep it"
	case "environment":
		return "Enter it to save it here"
	}

	return "Client secret"
}
