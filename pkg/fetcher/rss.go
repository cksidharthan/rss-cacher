package fetcher

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/mmcdole/gofeed"
	xhtml "golang.org/x/net/html"
)

type rss struct {
	client *client
}

func newRSS(c *client) *rss { return &rss{client: c} }

func (f *rss) Prepare(ctx context.Context, target string) (Prepared, error) {
	feedURL, err := normalizeURL(target)
	if err != nil {
		return Prepared{}, err
	}

	res, err := f.client.get(ctx, feedURL, nil)
	if err != nil {
		return Prepared{}, err
	}

	feed, err := parseFeed(res.Body, feedURL)
	if err != nil {
		// the address of a web page, look for the feed it announces
		discovered := discoverFeed(res.Body, feedURL)
		if discovered == "" {
			return Prepared{}, ErrNotAFeed
		}

		feedURL = discovered

		res, err = f.client.get(ctx, feedURL, nil)
		if err != nil {
			return Prepared{}, err
		}

		if feed, err = parseFeed(res.Body, feedURL); err != nil {
			return Prepared{}, ErrNotAFeed
		}
	}

	meta := feedMeta(feed)

	return Prepared{
		Target:      feedURL,
		ResolvedURL: feedURL,
		Name:        meta.Title,
		SiteURL:     meta.SiteURL,
		IconURL:     meta.IconURL,
		Description: meta.Description,
	}, nil
}

func (f *rss) Fetch(ctx context.Context, src store.Source) (*Result, error) {
	feedURL := src.ResolvedURL
	if feedURL == "" {
		feedURL = src.Target
	}

	return fetchFeed(ctx, f.client, src, feedURL, nil)
}

// itemBuilder turns an item of a feed into a stored item, a category adds what is its own to it.
type itemBuilder func(item *gofeed.Item, base store.Item) store.Item

// fetchFeed downloads a feed with the validators of the last fetch and reads its items.
func fetchFeed(ctx context.Context, c *client, src store.Source, feedURL string, build itemBuilder) (*Result, error) {
	res, err := c.get(ctx, feedURL, map[string]string{"If-None-Match": src.ETag, "If-Modified-Since": src.LastModified})
	if err != nil {
		return nil, err
	}

	if res.NotModified {
		return &Result{NotModified: true, Meta: store.Meta{ETag: src.ETag, LastModified: src.LastModified}}, nil
	}

	feed, err := parseFeed(res.Body, feedURL)
	if err != nil {
		return nil, ErrNotAFeed
	}

	meta := feedMeta(feed)
	meta.ETag = res.ETag
	meta.LastModified = res.LastModified

	items := make([]store.Item, 0, len(feed.Items))

	for _, entry := range feed.Items {
		item := baseItem(entry, feedURL)
		if build != nil {
			item = build(entry, item)
		}

		if item.GUID == "" {
			continue
		}

		items = append(items, item)
	}

	return &Result{Meta: meta, Items: items, Bytes: int64(len(res.Body))}, nil
}

func parseFeed(body []byte, feedURL string) (*gofeed.Feed, error) {
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("error parsing %s: %w", feedURL, err)
	}

	return feed, nil
}

func feedMeta(feed *gofeed.Feed) store.Meta {
	meta := store.Meta{
		Title:       strings.TrimSpace(feed.Title),
		SiteURL:     feed.Link,
		Description: textOf(feed.Description),
	}

	if feed.Image != nil {
		meta.IconURL = feed.Image.URL
	}

	return meta
}

// baseItem is the item of a feed with what every feed has: the text, the images and the links of the content, the
// enclosures and the date.
func baseItem(entry *gofeed.Item, feedURL string) store.Item {
	link := absolute(feedURL, entry.Link)

	raw := entry.Content
	if raw == "" {
		raw = entry.Description
	}

	content := sanitize(raw)
	images, links := extract(content, link)

	summary := textOf(entry.Description)
	if summary == "" {
		summary = textOf(raw)
	}

	if link != "" && !hasLink(links, link) {
		links = append([]store.Link{{URL: link, Title: entry.Title}}, links...)
	}

	if entry.Image != nil {
		images = appendUniqueImage(images, store.Image{URL: absolute(feedURL, entry.Image.URL), Alt: entry.Title})
	}

	var media []store.Media

	for _, enc := range entry.Enclosures {
		u := absolute(feedURL, enc.URL)
		if u == "" {
			continue
		}

		length, _ := strconv.ParseInt(enc.Length, 10, 64)
		if strings.HasPrefix(enc.Type, "image/") {
			images = appendUniqueImage(images, store.Image{URL: u})

			continue
		}

		media = append(media, store.Media{URL: u, Type: enc.Type, Length: length})
	}

	for _, u := range mediaThumbnails(entry) {
		images = appendUniqueImage(images, store.Image{URL: absolute(feedURL, u)})
	}

	published := time.Time{}

	switch {
	case entry.PublishedParsed != nil:
		published = *entry.PublishedParsed
	case entry.UpdatedParsed != nil:
		published = *entry.UpdatedParsed
	}

	item := store.Item{
		GUID:        firstNonEmpty(entry.GUID, link),
		Title:       strings.TrimSpace(textOf(entry.Title)),
		URL:         link,
		Summary:     summary,
		ContentHTML: content,
		Images:      images,
		Links:       links,
		Media:       media,
		PublishedAt: published,
	}

	if entry.Author != nil {
		item.Author = entry.Author.Name
	}

	return item
}

func hasLink(links []store.Link, u string) bool {
	for _, l := range links {
		if l.URL == u {
			return true
		}
	}

	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}

// mediaThumbnails are the thumbnails of the media rss extension, on the item or in its media:group.
func mediaThumbnails(entry *gofeed.Item) []string {
	var urls []string

	media := entry.Extensions["media"]

	for _, t := range media["thumbnail"] {
		urls = append(urls, t.Attrs["url"])
	}

	for _, g := range media["group"] {
		for _, t := range g.Children["thumbnail"] {
			urls = append(urls, t.Attrs["url"])
		}
	}

	return urls
}

// discoverFeed finds the address of the feed that a web page announces in its head.
func discoverFeed(body []byte, base string) string {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}

	var (
		found string
		walk  func(n *xhtml.Node)
	)

	walk = func(n *xhtml.Node) {
		if found != "" {
			return
		}

		if n.Type == xhtml.ElementNode && n.Data == "link" && strings.EqualFold(attr(n, "rel"), "alternate") {
			switch strings.ToLower(attr(n, "type")) {
			case "application/rss+xml", "application/atom+xml":
				found = absolute(base, attr(n, "href"))
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	return found
}
