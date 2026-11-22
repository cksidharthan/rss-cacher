// Package backup exports the sources and their items to a file, and restores them from one.
package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

// Version is the version of the format of the file, a file of a newer version is refused.
const Version = 1

var ErrInvalid = errors.New("this is not a backup of rss-cacher")

type File struct {
	Version    int       `json:"version"`
	ExportedAt time.Time `json:"exported_at"`
	Sources    []Source  `json:"sources"`
}

type Source struct {
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Category     string `json:"category"`
	Target       string `json:"target"`
	ResolvedURL  string `json:"resolved_url,omitempty"`
	SiteURL      string `json:"site_url,omitempty"`
	IconURL      string `json:"icon_url,omitempty"`
	Description  string `json:"description,omitempty"`
	Active       bool   `json:"active"`
	AuthRequired bool   `json:"auth_required"`
	// Token is in the file, so the feed addresses in the readers keep working after a restore. The file has to be
	// kept like a password.
	Token string      `json:"token"`
	Items []ItemEntry `json:"items,omitempty"`
}

type ItemEntry struct {
	GUID        string         `json:"guid"`
	Title       string         `json:"title"`
	URL         string         `json:"url,omitempty"`
	Author      string         `json:"author,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	ContentHTML string         `json:"content_html,omitempty"`
	Images      []store.Image  `json:"images,omitempty"`
	Links       []store.Link   `json:"links,omitempty"`
	Media       []store.Media  `json:"media,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`
	PublishedAt time.Time      `json:"published_at"`
}

// Export writes every source, with its items when withItems is set.
func Export(st *store.Store, w io.Writer, withItems bool) error {
	sources, err := st.Sources()
	if err != nil {
		return err
	}

	file := File{Version: Version, ExportedAt: time.Now().UTC(), Sources: make([]Source, 0, len(sources))}

	for _, src := range sources {
		out := Source{
			Name: src.Name, Slug: src.Slug, Category: src.Category, Target: src.Target, ResolvedURL: src.ResolvedURL,
			SiteURL: src.SiteURL, IconURL: src.IconURL, Description: src.Description, Active: src.Active,
			AuthRequired: src.AuthRequired, Token: src.Token,
		}

		if withItems {
			items, err := st.Items(src.ID, 0, 0)
			if err != nil {
				return err
			}

			for _, it := range items {
				out.Items = append(out.Items, ItemEntry{
					GUID: it.GUID, Title: it.Title, URL: it.URL, Author: it.Author, Summary: it.Summary, ContentHTML: it.ContentHTML,
					Images: it.Images, Links: it.Links, Media: it.Media, Extra: it.Extra, PublishedAt: it.PublishedAt,
				})
			}
		}

		file.Sources = append(file.Sources, out)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")

	return enc.Encode(file)
}

// Summary is what an import did.
type Summary struct {
	Added   int // sources that were new
	Skipped int // sources that were followed already, their items are still merged in
	Items   int // items that were new
}

// Import restores a backup. A source that is followed already (same category and target) keeps its settings, the
// items of the file are added to it. The others are made, with the token, auth setting and paused state of the file.
func Import(st *store.Store, r io.Reader, keep int) (Summary, error) {
	var file File

	if err := json.NewDecoder(r).Decode(&file); err != nil || file.Version == 0 {
		return Summary{}, ErrInvalid
	}

	if file.Version > Version {
		return Summary{}, fmt.Errorf("the backup is of a newer version (%d) than this application reads (%d)", file.Version, Version)
	}

	var sum Summary

	for _, in := range file.Sources {
		if !validCategory(in.Category) || in.Target == "" || in.Name == "" {
			return sum, fmt.Errorf("%w: a source has no name, target or a known category", ErrInvalid)
		}

		src, err := st.FindSourceByTarget(in.Category, in.Target)

		switch {
		case err == nil:
			sum.Skipped++
		case errors.Is(err, store.ErrNotFound):
			src, err = st.AddSource(store.NewSource{
				Name: in.Name, Category: in.Category, Target: in.Target, ResolvedURL: in.ResolvedURL, SiteURL: in.SiteURL,
				IconURL: in.IconURL, Description: in.Description, AuthRequired: in.AuthRequired, Token: in.Token, Paused: !in.Active,
			})
			if err != nil {
				return sum, err
			}

			sum.Added++
		default:
			return sum, err
		}

		if len(in.Items) == 0 {
			continue
		}

		items := make([]store.Item, 0, len(in.Items))
		for _, it := range in.Items {
			if it.GUID == "" {
				continue
			}

			items = append(items, store.Item{
				GUID: it.GUID, Title: it.Title, URL: it.URL, Author: it.Author, Summary: it.Summary, ContentHTML: it.ContentHTML,
				Images: it.Images, Links: it.Links, Media: it.Media, Extra: it.Extra, PublishedAt: it.PublishedAt,
			})
		}

		added, err := st.SaveItems(src.ID, items, keep)
		if err != nil {
			return sum, err
		}

		sum.Items += added
	}

	return sum, nil
}

func validCategory(c string) bool {
	for _, known := range db.Categories {
		if c == known {
			return true
		}
	}

	return false
}
