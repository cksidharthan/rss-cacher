package fetcher

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/mmcdole/gofeed"
)

const youtubeFeedBase = "https://www.youtube.com/feeds/videos.xml"

var (
	channelIDPattern = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	handlePattern    = regexp.MustCompile(`^@[A-Za-z0-9._-]{3,100}$`)
	// the channel id in the page of a channel
	pageChannelID = regexp.MustCompile(`"(?:channelId|externalId|browseId)":"(UC[A-Za-z0-9_-]{22})"`)
	canonicalID   = regexp.MustCompile(`youtube\.com/channel/(UC[A-Za-z0-9_-]{22})`)
)

type youtube struct {
	client *client
}

func newYoutube(c *client) *youtube { return &youtube{client: c} }

// Prepare accepts a channel id, a handle (@name), the address of a channel or a playlist.
func (f *youtube) Prepare(ctx context.Context, target string) (Prepared, error) {
	feedURL, normalized, err := f.resolve(ctx, target)
	if err != nil {
		return Prepared{}, err
	}

	res, err := f.client.get(ctx, feedURL, nil)
	if err != nil {
		return Prepared{}, fmt.Errorf("error fetching the youtube feed: %w", err)
	}

	feed, err := parseFeed(res.Body, feedURL)
	if err != nil {
		return Prepared{}, ErrNotAFeed
	}

	meta := feedMeta(feed)

	return Prepared{
		Target:      normalized,
		ResolvedURL: feedURL,
		Name:        meta.Title,
		SiteURL:     meta.SiteURL,
		IconURL:     meta.IconURL,
		Description: meta.Description,
	}, nil
}

// resolve finds the feed address of a channel or playlist, and the normal form of the target.
func (f *youtube) resolve(ctx context.Context, target string) (feedURL, normalized string, err error) {
	target = strings.TrimSpace(target)

	switch {
	case channelIDPattern.MatchString(target):
		return youtubeFeedBase + "?channel_id=" + target, target, nil
	case handlePattern.MatchString(target):
		return f.fromPage(ctx, "https://www.youtube.com/"+target, target)
	}

	raw, err := normalizeURL(target)
	if err != nil {
		return "", "", fmt.Errorf("%w: enter a channel id, a @handle, or the address of a channel or playlist", ErrInvalidTarget)
	}

	u, _ := url.Parse(raw)
	if !strings.HasSuffix(u.Hostname(), "youtube.com") && u.Hostname() != "youtu.be" {
		return "", "", fmt.Errorf("%w: that is not a youtube address", ErrInvalidTarget)
	}

	if list := u.Query().Get("list"); list != "" {
		return youtubeFeedBase + "?playlist_id=" + url.QueryEscape(list), "https://www.youtube.com/playlist?list=" + list, nil
	}

	if id := strings.TrimPrefix(u.Path, "/channel/"); id != u.Path && channelIDPattern.MatchString(strings.Trim(id, "/")) {
		id = strings.Trim(id, "/")

		return youtubeFeedBase + "?channel_id=" + id, "https://www.youtube.com/channel/" + id, nil
	}

	// /@handle, /c/name or /user/name: the page knows the channel id
	return f.fromPage(ctx, raw, raw)
}

func (f *youtube) fromPage(ctx context.Context, pageURL, normalized string) (string, string, error) {
	res, err := f.client.get(ctx, pageURL, map[string]string{"Accept": "text/html", "Accept-Language": "en"})
	if err != nil {
		return "", "", fmt.Errorf("error finding the channel: %w", err)
	}

	for _, pattern := range []*regexp.Regexp{canonicalID, pageChannelID} {
		if m := pattern.FindSubmatch(res.Body); m != nil {
			return youtubeFeedBase + "?channel_id=" + string(m[1]), normalized, nil
		}
	}

	return "", "", fmt.Errorf("%w: no channel was found at that address", ErrInvalidTarget)
}

func (f *youtube) Fetch(ctx context.Context, src store.Source) (*Result, error) {
	feedURL := src.ResolvedURL
	if feedURL == "" {
		var err error
		if feedURL, _, err = f.resolve(ctx, src.Target); err != nil {
			return nil, err
		}
	}

	return fetchFeed(ctx, f.client, src, feedURL, buildVideo)
}

// buildVideo makes the content of a video: its thumbnail, linked to the video, and its description.
func buildVideo(entry *gofeed.Item, item store.Item) store.Item {
	id := ""
	if v := entry.Extensions["yt"]["videoId"]; len(v) > 0 {
		id = v[0].Value
	}

	description := ""

	for _, g := range entry.Extensions["media"]["group"] {
		if d := g.Children["description"]; len(d) > 0 {
			description = d[0].Value
		}
	}

	if id != "" && len(item.Images) == 0 {
		item.Images = []store.Image{{URL: "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg", Alt: item.Title}}
	}

	var b strings.Builder

	if len(item.Images) > 0 {
		fmt.Fprintf(&b, `<p><a href="%s"><img src="%s" alt="%s"></a></p>`, esc(item.URL), esc(item.Images[0].URL), esc(item.Title))
	}

	if description != "" {
		for _, para := range strings.Split(strings.TrimSpace(description), "\n\n") {
			fmt.Fprintf(&b, "<p>%s</p>", strings.ReplaceAll(esc(para), "\n", "<br>"))
		}

		// the links in the description of a video
		_, links := extract(sanitize(linkify(description)), item.URL)
		item.Links = mergeLinks(item.Links, links)
		item.Summary = textOf(description)
	}

	item.ContentHTML = b.String()

	extra := map[string]any{"video_id": id}

	for _, c := range entry.Extensions["media"]["group"] {
		for _, community := range c.Children["community"] {
			for _, stats := range community.Children["statistics"] {
				extra["views"] = stats.Attrs["views"]
			}
		}
	}

	item.Extra = extra

	return item
}

var urlInText = regexp.MustCompile(`https?://[^\s<>"']+`)

// linkify turns the addresses in plain text into links, so they can be found as links.
func linkify(text string) string {
	return urlInText.ReplaceAllStringFunc(text, func(u string) string {
		return fmt.Sprintf(`<a href="%s">%s</a>`, u, u)
	})
}

func mergeLinks(a, b []store.Link) []store.Link {
	for _, l := range b {
		if !hasLink(a, l.URL) {
			a = append(a, l)
		}
	}

	return a
}
