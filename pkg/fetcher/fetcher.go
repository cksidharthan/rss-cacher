// Package fetcher downloads the sources and turns what they give into items.
package fetcher

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

var (
	ErrInvalidTarget = errors.New("invalid target")
	ErrNotAFeed      = errors.New("the address does not point to an rss or atom feed")
	ErrNotConfigured = errors.New("not configured")
)

// Result is what a fetch of a source gave.
type Result struct {
	Meta  store.Meta
	Items []store.Item
	// NotModified is set when the source said nothing changed since the validators of the last fetch.
	NotModified bool
	// Bytes is the size of what was downloaded.
	Bytes int64
}

// Prepared is a target that is checked and normalized, to make a source of.
type Prepared struct {
	Target      string
	ResolvedURL string
	Name        string // a name for the source, the title of what was found
	SiteURL     string
	IconURL     string
	Description string
}

// Fetcher knows one category of sources.
type Fetcher interface {
	// Prepare checks that the target works, and finds what a source needs to be made of it.
	Prepare(ctx context.Context, target string) (Prepared, error)
	// Fetch downloads the source and returns its items, the newest first.
	Fetch(ctx context.Context, src store.Source) (*Result, error)
}

// RateLimitedError is returned when the source asks to come back later.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited, retry in %s", e.RetryAfter.Round(time.Second))
}

// Set is the fetchers of all the categories.
type Set map[string]Fetcher

func NewSet(cfg *config.Config, redditCreds CredsFunc) Set {
	client := newClient(cfg.FetchUserAgent, cfg.PollTimeout, cfg.FetchMaxBodyBytes)

	return Set{
		db.CategoryRSS:     newRSS(client),
		db.CategoryYoutube: newYoutube(client),
		db.CategoryReddit:  newReddit(cfg, redditCreds),
	}
}
