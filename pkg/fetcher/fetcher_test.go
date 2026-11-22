package fetcher

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/stretchr/testify/require"
)

const rssBody = `<?xml version="1.0"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:media="http://search.yahoo.com/mrss/">
<channel><title>Example</title><link>https://example.com</link><description>An example</description>
<item><title>Hello</title><link>/posts/1</link><guid>p1</guid><pubDate>Mon, 02 Jan 2026 15:04:05 +0000</pubDate>
<description>short</description>
<content:encoded><![CDATA[<p>Body <a href="/x">link</a> <img src="/img.png" alt="pic"><script>alert(1)</script></p>]]></content:encoded>
<enclosure url="https://example.com/a.mp3" length="42" type="audio/mpeg"/>
<media:thumbnail url="https://example.com/thumb.jpg"/>
</item></channel></rss>`

func testClient() *client { return newClient("test", 5*time.Second, 1<<20) }

func TestRSSFetchParsesTextImagesAndLinks(t *testing.T) {
	var gotConditional string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotConditional = r.Header.Get("If-None-Match")
		if gotConditional == `"v1"` {
			w.WriteHeader(http.StatusNotModified)

			return
		}

		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, rssBody)
	}))
	defer srv.Close()

	f := newRSS(testClient())
	src := store.Source{Target: srv.URL, ResolvedURL: srv.URL}

	res, err := f.Fetch(context.Background(), src)
	require.NoError(t, err)
	require.Equal(t, "Example", res.Meta.Title)
	require.Equal(t, `"v1"`, res.Meta.ETag)
	require.Len(t, res.Items, 1)

	it := res.Items[0]
	require.Equal(t, "p1", it.GUID)
	require.Equal(t, "Hello", it.Title)
	require.Equal(t, srv.URL+"/posts/1", it.URL)
	require.NotContains(t, it.ContentHTML, "<script", "html is sanitized")
	require.Contains(t, it.ContentHTML, "Body")
	require.Equal(t, "short", it.Summary)
	require.Equal(t, srv.URL+"/img.png", it.Images[0].URL)
	require.Equal(t, "https://example.com/thumb.jpg", it.Images[1].URL)
	require.Equal(t, srv.URL+"/posts/1", it.Links[0].URL)
	require.Contains(t, it.Links[1].URL, "/x")
	require.Equal(t, "audio/mpeg", it.Media[0].Type)
	require.EqualValues(t, 42, it.Media[0].Length)
	require.Equal(t, 2026, it.PublishedAt.Year())

	// conditional get with the validators of the last fetch
	src.ETag = res.Meta.ETag
	res, err = f.Fetch(context.Background(), src)
	require.NoError(t, err)
	require.True(t, res.NotModified)
	require.Equal(t, `"v1"`, gotConditional)
}

func TestRSSPrepareDiscoversFeedOfAWebPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `<html><head><link rel="alternate" type="application/rss+xml" href="/feed.xml"></head><body>hi</body></html>`)
	})
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, rssBody) })

	srv := httptest.NewServer(mux)
	defer srv.Close()

	p, err := newRSS(testClient()).Prepare(context.Background(), srv.URL)
	require.NoError(t, err)
	require.Equal(t, srv.URL+"/feed.xml", p.ResolvedURL)
	require.Equal(t, "Example", p.Name)

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, "<html></html>") }))
	defer plain.Close()

	_, err = newRSS(testClient()).Prepare(context.Background(), plain.URL)
	require.ErrorIs(t, err, ErrNotAFeed)
}

func TestSubredditNames(t *testing.T) {
	for in, want := range map[string]string{
		"golang":                               "golang",
		"r/golang":                             "golang",
		"/r/golang/":                           "golang",
		"https://www.reddit.com/r/golang/new/": "golang",
		"https://reddit.com/r/neovim.rss":      "neovim",
		"reddit.com/r/selfhosted/comments/abc/foo": "selfhosted",
	} {
		got, err := subreddit(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}

	for _, bad := range []string{"", "a", "has space", "r/", "https://example.com/"} {
		_, err := subreddit(bad)
		require.ErrorIs(t, err, ErrInvalidTarget, bad)
	}
}

func TestRedditPostBecomesAnItem(t *testing.T) {
	post := redditPost{
		Name: "t3_abc", Title: "A &amp; B", Author: "bob", Subreddit: "golang", Permalink: "/r/golang/comments/abc/a_b/",
		IsSelf: true, SelftextHTML: `<div class="md"><p>hello <a href="https://go.dev">go</a></p><script>x()</script></div>`,
		Score: 12, NumComments: 3, CreatedUTC: 1767225600, LinkFlairText: "News",
	}

	it := post.item()
	require.Equal(t, "t3_abc", it.GUID)
	require.Equal(t, "[News] A & B", it.Title)
	require.Equal(t, "https://www.reddit.com/r/golang/comments/abc/a_b/", it.URL)
	require.Equal(t, "u/bob", it.Author)
	require.Equal(t, "hello go", it.Summary)
	require.NotContains(t, it.ContentHTML, "<script")
	require.Contains(t, it.ContentHTML, "submitted by")
	require.Equal(t, "https://go.dev", it.Links[1].URL)
	require.Equal(t, 2026, it.PublishedAt.Year())
	require.EqualValues(t, 12, it.Extra["score"])

	link := redditPost{
		Name: "t3_img", Title: "pic", Author: "al", Subreddit: "pics", Permalink: "/r/pics/comments/img/pic/",
		URL: "https://i.redd.it/pic.jpg", Domain: "i.redd.it", PostHint: "image",
	}.item()
	require.Equal(t, "https://i.redd.it/pic.jpg", link.Images[0].URL)
	require.Contains(t, link.ContentHTML, `<img src="https://i.redd.it/pic.jpg"`)
}

func TestYoutubeTargets(t *testing.T) {
	y := newYoutube(testClient())
	ctx := context.Background()

	id := "UC" + "abcdefghijklmnopqrstuv"
	feedURL, _, err := y.resolve(ctx, id)
	require.NoError(t, err)
	require.Equal(t, youtubeFeedBase+"?channel_id="+id, feedURL)

	feedURL, _, err = y.resolve(ctx, "https://www.youtube.com/channel/"+id)
	require.NoError(t, err)
	require.Equal(t, youtubeFeedBase+"?channel_id="+id, feedURL)

	feedURL, _, err = y.resolve(ctx, "https://www.youtube.com/playlist?list=PLabc123")
	require.NoError(t, err)
	require.Equal(t, youtubeFeedBase+"?playlist_id=PLabc123", feedURL)

	_, _, err = y.resolve(ctx, "https://vimeo.com/foo")
	require.ErrorIs(t, err, ErrInvalidTarget)
}

const youtubeBody = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns:media="http://search.yahoo.com/mrss/" xmlns="http://www.w3.org/2005/Atom">
<title>Chan</title><link rel="alternate" href="https://www.youtube.com/channel/UCx"/>
<entry><id>yt:video:VID1</id><yt:videoId>VID1</yt:videoId><title>Video one</title>
<link rel="alternate" href="https://www.youtube.com/watch?v=VID1"/><author><name>Chan</name></author>
<published>2026-01-02T15:04:05+00:00</published>
<media:group><media:title>Video one</media:title><media:thumbnail url="https://i2.ytimg.com/vi/VID1/hqdefault.jpg" width="480" height="360"/>
<media:description>Line one
https://example.com/more</media:description>
<media:community><media:statistics views="99"/></media:community></media:group></entry></feed>`

func TestYoutubeFeedBecomesVideos(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, youtubeBody) }))
	defer srv.Close()

	res, err := newYoutube(testClient()).Fetch(context.Background(), store.Source{ResolvedURL: srv.URL})
	require.NoError(t, err)
	require.Len(t, res.Items, 1)

	it := res.Items[0]
	require.Equal(t, "Video one", it.Title)
	require.Equal(t, "https://www.youtube.com/watch?v=VID1", it.URL)
	require.Equal(t, "Chan", it.Author)
	require.Equal(t, "https://i2.ytimg.com/vi/VID1/hqdefault.jpg", it.Images[0].URL)
	require.Contains(t, it.ContentHTML, "Line one")
	require.Contains(t, it.Summary, "Line one")
	require.Equal(t, "VID1", it.Extra["video_id"])
	require.Equal(t, "99", it.Extra["views"])

	var found bool

	for _, l := range it.Links {
		found = found || l.URL == "https://example.com/more"
	}

	require.True(t, found, "links of the description are kept")
}

func TestRateLimitIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	_, err := newRSS(testClient()).Fetch(context.Background(), store.Source{Target: srv.URL})

	var limited *RateLimitedError
	require.ErrorAs(t, err, &limited)
	require.Equal(t, 7*time.Second, limited.RetryAfter)
}
