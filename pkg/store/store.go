// Package store reads and writes the sources and the items of the application.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

var (
	ErrNotFound = errors.New("not found")
)

// Source is a feed, channel or subreddit that is polled.
type Source struct {
	ID           string
	Name         string
	Slug         string
	Category     string
	Target       string
	ResolvedURL  string
	SiteURL      string
	IconURL      string
	Description  string
	Active       bool
	AuthRequired bool
	Token        string

	LastFetchedAt time.Time
	LastSuccessAt time.Time
	LastError     string
	Failures      int
	ETag          string
	LastModified  string
	Updated       time.Time
}

// Item is what is stored of an entry of a source.
type Item struct {
	ID          string
	GUID        string
	Title       string
	URL         string
	Author      string
	Summary     string
	ContentHTML string
	Images      []Image
	Links       []Link
	Media       []Media
	Extra       map[string]any
	PublishedAt time.Time
}

type Image struct {
	URL string `json:"url"`
	Alt string `json:"alt,omitempty"`
}

type Link struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

type Media struct {
	URL    string `json:"url"`
	Type   string `json:"type,omitempty"` // mime type
	Length int64  `json:"length,omitempty"`
}

type Store struct {
	app core.App
}

func New(app core.App) *Store {
	return &Store{app: app}
}

// NewToken makes the secret of a feed: 24 random bytes, url safe.
func NewToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("error making a token: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes the part of the feed address of a name.
func Slugify(name string) string {
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(slug) > 64 {
		slug = strings.Trim(slug[:64], "-")
	}

	if slug == "" {
		slug = "source"
	}

	return slug
}

func toSource(r *core.Record) Source {
	return Source{
		ID:            r.Id,
		Name:          r.GetString("name"),
		Slug:          r.GetString("slug"),
		Category:      r.GetString("category"),
		Target:        r.GetString("target"),
		ResolvedURL:   r.GetString("resolved_url"),
		SiteURL:       r.GetString("site_url"),
		IconURL:       r.GetString("icon_url"),
		Description:   r.GetString("description"),
		Active:        r.GetBool("active"),
		AuthRequired:  r.GetBool("auth_required"),
		Token:         r.GetString("token"),
		LastFetchedAt: r.GetDateTime("last_fetched_at").Time(),
		LastSuccessAt: r.GetDateTime("last_success_at").Time(),
		LastError:     r.GetString("last_error"),
		Failures:      r.GetInt("failures"),
		ETag:          r.GetString("etag"),
		LastModified:  r.GetString("last_modified"),
		Updated:       r.GetDateTime("updated").Time(),
	}
}

// NewSource is what is needed to add a source.
type NewSource struct {
	Name         string
	Category     string
	Target       string
	ResolvedURL  string
	SiteURL      string
	IconURL      string
	Description  string
	AuthRequired bool
	// Token and Paused are set when a source is restored from a backup, a new source gets a new token and is active
	Token  string
	Paused bool
}

// AddSource stores a source. Its slug is made of the name, with a number added when it is taken.
func (s *Store) AddSource(in NewSource) (Source, error) {
	collection, err := s.app.FindCollectionByNameOrId(db.SourcesCollection)
	if err != nil {
		return Source{}, fmt.Errorf("error finding the sources collection: %w", err)
	}

	token := in.Token
	if token == "" {
		var err error
		if token, err = NewToken(); err != nil {
			return Source{}, err
		}
	}

	slug, err := s.freeSlug(Slugify(in.Name))
	if err != nil {
		return Source{}, err
	}

	record := core.NewRecord(collection)
	record.Set("name", in.Name)
	record.Set("slug", slug)
	record.Set("category", in.Category)
	record.Set("target", in.Target)
	record.Set("resolved_url", in.ResolvedURL)
	record.Set("site_url", in.SiteURL)
	record.Set("icon_url", in.IconURL)
	record.Set("description", in.Description)
	record.Set("active", !in.Paused)
	record.Set("auth_required", in.AuthRequired)
	record.Set("token", token)

	if err := s.app.Save(record); err != nil {
		return Source{}, fmt.Errorf("error saving the source: %w", err)
	}

	return toSource(record), nil
}

func (s *Store) freeSlug(base string) (string, error) {
	slug := base

	for i := 2; ; i++ {
		_, err := s.app.FindFirstRecordByData(db.SourcesCollection, "slug", slug)
		if errors.Is(err, sql.ErrNoRows) {
			return slug, nil
		}

		if err != nil {
			return "", fmt.Errorf("error checking the slug: %w", err)
		}

		slug = fmt.Sprintf("%s-%d", base, i)
	}
}

// Sources returns every source, grouped by category in the order of db.Categories, then by name.
func (s *Store) Sources() ([]Source, error) {
	records, err := s.app.FindAllRecords(db.SourcesCollection)
	if err != nil {
		return nil, fmt.Errorf("error finding sources: %w", err)
	}

	sources := make([]Source, 0, len(records))
	for _, r := range records {
		sources = append(sources, toSource(r))
	}

	order := func(category string) int {
		for i, c := range db.Categories {
			if c == category {
				return i
			}
		}

		return len(db.Categories)
	}

	sortSources(sources, order)

	return sources, nil
}

func (s *Store) FindSource(id string) (Source, error) {
	record, err := s.app.FindRecordById(db.SourcesCollection, id)
	if err != nil {
		return Source{}, notFound(err)
	}

	return toSource(record), nil
}

func (s *Store) FindSourceBySlug(slug string) (Source, error) {
	record, err := s.app.FindFirstRecordByData(db.SourcesCollection, "slug", slug)
	if err != nil {
		return Source{}, notFound(err)
	}

	return toSource(record), nil
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

func (s *Store) update(id string, set func(r *core.Record)) (Source, error) {
	record, err := s.app.FindRecordById(db.SourcesCollection, id)
	if err != nil {
		return Source{}, notFound(err)
	}

	set(record)

	if err := s.app.Save(record); err != nil {
		return Source{}, fmt.Errorf("error saving the source: %w", err)
	}

	return toSource(record), nil
}

// SetAuthRequired changes whether the feed of the source needs its token.
func (s *Store) SetAuthRequired(id string, required bool) (Source, error) {
	return s.update(id, func(r *core.Record) { r.Set("auth_required", required) })
}

// SetActive pauses or resumes the polling of the source. The feed of a paused source is not served.
func (s *Store) SetActive(id string, active bool) (Source, error) {
	return s.update(id, func(r *core.Record) { r.Set("active", active) })
}

// RotateToken gives the source a new token, the old feed address stops working.
func (s *Store) RotateToken(id string) (Source, error) {
	token, err := NewToken()
	if err != nil {
		return Source{}, err
	}

	return s.update(id, func(r *core.Record) { r.Set("token", token) })
}

// SetResolvedURL keeps the address that was found for the target of the source.
func (s *Store) SetResolvedURL(id, resolved string) error {
	_, err := s.update(id, func(r *core.Record) { r.Set("resolved_url", resolved) })

	return err
}

func (s *Store) DeleteSource(id string) error {
	record, err := s.app.FindRecordById(db.SourcesCollection, id)
	if err != nil {
		return notFound(err)
	}

	// the items go with the source, the relation cascades
	if err := s.app.Delete(record); err != nil {
		return fmt.Errorf("error deleting the source: %w", err)
	}

	return nil
}

// Meta is what a fetch learned about the source itself.
type Meta struct {
	Title        string
	SiteURL      string
	IconURL      string
	Description  string
	ETag         string
	LastModified string
}

// RecordSuccess stores the outcome of a fetch that worked. Empty values of the meta keep what is there.
func (s *Store) RecordSuccess(id string, meta Meta, at time.Time) error {
	_, err := s.update(id, func(r *core.Record) {
		r.Set("last_fetched_at", types.NowDateTime())
		r.Set("last_success_at", at.UTC().Format(types.DefaultDateLayout))
		r.Set("last_error", "")
		r.Set("failures", 0)
		r.Set("etag", meta.ETag)
		r.Set("last_modified", meta.LastModified)

		for field, value := range map[string]string{
			"site_url":    meta.SiteURL,
			"icon_url":    meta.IconURL,
			"description": meta.Description,
		} {
			if value != "" {
				r.Set(field, value)
			}
		}
	})

	return err
}

// RecordFailure stores the outcome of a fetch that failed, and returns the number of failures in a row.
func (s *Store) RecordFailure(id, message string) (int, error) {
	if len(message) > 1000 {
		message = message[:1000]
	}

	var failures int

	_, err := s.update(id, func(r *core.Record) {
		failures = r.GetInt("failures") + 1
		r.Set("last_fetched_at", types.NowDateTime())
		r.Set("last_error", message)
		r.Set("failures", failures)
	})

	return failures, err
}

func toItem(r *core.Record) Item {
	item := Item{
		ID:          r.Id,
		GUID:        r.GetString("guid"),
		Title:       r.GetString("title"),
		URL:         r.GetString("url"),
		Author:      r.GetString("author"),
		Summary:     r.GetString("summary"),
		ContentHTML: r.GetString("content_html"),
		PublishedAt: r.GetDateTime("published_at").Time(),
	}

	_ = r.UnmarshalJSONField("images", &item.Images)
	_ = r.UnmarshalJSONField("links", &item.Links)
	_ = r.UnmarshalJSONField("media", &item.Media)
	_ = r.UnmarshalJSONField("extra", &item.Extra)

	return item
}

// SaveItems stores the items of a source. Items that are stored already are updated, the number of new ones is
// returned. Then the items past the newest keep are removed.
func (s *Store) SaveItems(sourceID string, items []Item, keep int) (int, error) {
	collection, err := s.app.FindCollectionByNameOrId(db.ItemsCollection)
	if err != nil {
		return 0, fmt.Errorf("error finding the items collection: %w", err)
	}

	added := 0

	err = s.app.RunInTransaction(func(tx core.App) error {
		for _, item := range items {
			record, err := tx.FindFirstRecordByFilter(db.ItemsCollection, "source = {:source} && guid = {:guid}",
				dbx.Params{"source": sourceID, "guid": item.GUID})

			switch {
			case errors.Is(err, sql.ErrNoRows):
				record = core.NewRecord(collection)
				record.Set("source", sourceID)
				record.Set("guid", item.GUID)

				added++
			case err != nil:
				return fmt.Errorf("error finding an item: %w", err)
			case unchanged(record, item):
				// polled again and again, an item that is the same is not written again
				continue
			}

			published := item.PublishedAt
			if published.IsZero() {
				// a feed without dates, the first time it is seen is the best there is, and it stays the same after
				published = record.GetDateTime("published_at").Time()
			}

			if published.IsZero() {
				published = time.Now()
			}

			record.Set("title", item.Title)
			record.Set("url", item.URL)
			record.Set("author", item.Author)
			record.Set("summary", item.Summary)
			record.Set("content_html", item.ContentHTML)
			record.Set("images", item.Images)
			record.Set("links", item.Links)
			record.Set("media", item.Media)
			record.Set("extra", item.Extra)
			record.Set("published_at", published.UTC().Format(types.DefaultDateLayout))

			if err := tx.Save(record); err != nil {
				return fmt.Errorf("error saving an item: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return 0, err
	}

	if keep > 0 {
		if err := s.prune(sourceID, keep); err != nil {
			return added, err
		}
	}

	return added, nil
}

// prune removes the items of the source past the newest keep.
func (s *Store) prune(sourceID string, keep int) error {
	old, err := s.app.FindRecordsByFilter(db.ItemsCollection, "source = {:source}", "-published_at,-created", 0, keep,
		dbx.Params{"source": sourceID})
	if err != nil {
		return fmt.Errorf("error finding the old items: %w", err)
	}

	for _, r := range old {
		if err := s.app.Delete(r); err != nil {
			return fmt.Errorf("error deleting an old item: %w", err)
		}
	}

	return nil
}

// FindSourceByTarget finds the source of a category that follows the target.
func (s *Store) FindSourceByTarget(category, target string) (Source, error) {
	record, err := s.app.FindFirstRecordByFilter(db.SourcesCollection, "category = {:category} && target = {:target}",
		dbx.Params{"category": category, "target": target})
	if err != nil {
		return Source{}, notFound(err)
	}

	return toSource(record), nil
}

// Items returns the newest items of a source, limit 0 returns all of them.
func (s *Store) Items(sourceID string, limit, offset int) ([]Item, error) {
	records, err := s.app.FindRecordsByFilter(db.ItemsCollection, "source = {:source}", "-published_at,-created", limit, offset,
		dbx.Params{"source": sourceID})
	if err != nil {
		return nil, fmt.Errorf("error finding items: %w", err)
	}

	items := make([]Item, 0, len(records))
	for _, r := range records {
		items = append(items, toItem(r))
	}

	return items, nil
}

// ItemCount is the number of items stored for a source.
func (s *Store) ItemCount(sourceID string) (int64, error) {
	return s.app.CountRecords(db.ItemsCollection, dbx.HashExp{"source": sourceID})
}

// UserCount is the number of accounts.
func (s *Store) UserCount() (int64, error) {
	return s.app.CountRecords(db.UsersCollection)
}

// unchanged is whether the stored record has the text of the item already.
func unchanged(record *core.Record, item Item) bool {
	return record.GetString("title") == item.Title &&
		record.GetString("url") == item.URL &&
		record.GetString("author") == item.Author &&
		record.GetString("summary") == item.Summary &&
		record.GetString("content_html") == item.ContentHTML
}

// Setting returns a setting, ok is false when it was never set.
func (s *Store) Setting(key string) (value string, ok bool, err error) {
	record, err := s.app.FindFirstRecordByData(db.SettingsCollection, "key", key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("error finding the setting: %w", err)
	}

	return record.GetString("value"), true, nil
}

// SetSetting stores a setting.
func (s *Store) SetSetting(key, value string) error {
	record, err := s.app.FindFirstRecordByData(db.SettingsCollection, "key", key)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		collection, err := s.app.FindCollectionByNameOrId(db.SettingsCollection)
		if err != nil {
			return fmt.Errorf("error finding the settings collection: %w", err)
		}

		record = core.NewRecord(collection)
		record.Set("key", key)
	case err != nil:
		return fmt.Errorf("error finding the setting: %w", err)
	}

	record.Set("value", value)

	if err := s.app.Save(record); err != nil {
		return fmt.Errorf("error saving the setting: %w", err)
	}

	return nil
}

// DeleteSetting removes a setting, it is no error when there is none.
func (s *Store) DeleteSetting(key string) error {
	record, err := s.app.FindFirstRecordByData(db.SettingsCollection, "key", key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("error finding the setting: %w", err)
	}

	return s.app.Delete(record)
}
