// Package feedout writes the items of a source as an rss feed.
package feedout

import (
	"encoding/xml"
	"io"
	"strings"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/store"
)

type rssDoc struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Atom    string   `xml:"xmlns:atom,attr"`
	Content string   `xml:"xmlns:content,attr"`
	DC      string   `xml:"xmlns:dc,attr"`
	Media   string   `xml:"xmlns:media,attr"`
	Channel channel  `xml:"channel"`
}

type channel struct {
	Title         string     `xml:"title"`
	Link          string     `xml:"link"`
	Description   string     `xml:"description"`
	Generator     string     `xml:"generator"`
	LastBuildDate string     `xml:"lastBuildDate,omitempty"`
	TTL           int        `xml:"ttl,omitempty"`
	Self          atomLink   `xml:"atom:link"`
	Image         *chanImage `xml:"image,omitempty"`
	Items         []item     `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type chanImage struct {
	URL   string `xml:"url"`
	Title string `xml:"title"`
	Link  string `xml:"link"`
}

type item struct {
	Title       string      `xml:"title"`
	Link        string      `xml:"link,omitempty"`
	GUID        guid        `xml:"guid"`
	PubDate     string      `xml:"pubDate,omitempty"`
	Creator     string      `xml:"dc:creator,omitempty"`
	Description string      `xml:"description"`
	Content     cdata       `xml:"content:encoded"`
	Enclosure   *enclosure  `xml:"enclosure,omitempty"`
	Thumbnail   *mediaThumb `xml:"media:thumbnail,omitempty"`
}

type guid struct {
	Value     string `xml:",chardata"`
	Permalink bool   `xml:"isPermaLink,attr"`
}

type cdata struct {
	Value string `xml:",cdata"`
}

type enclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

type mediaThumb struct {
	URL string `xml:"url,attr"`
}

// Channel is what the feed says about the source.
type Channel struct {
	Title       string
	Link        string
	Description string
	ImageURL    string
	// Self is the address of the feed itself, without the token
	Self string
	// TTL is how many minutes a reader may keep the feed before it asks again
	TTL int
}

// Write writes the feed as rss 2.0, with the content of the items in content:encoded and their pictures as
// media:thumbnail, which the readers show.
func Write(w io.Writer, ch Channel, items []store.Item, built time.Time) error {
	doc := rssDoc{
		Version: "2.0",
		Atom:    "http://www.w3.org/2005/Atom",
		Content: "http://purl.org/rss/1.0/modules/content/",
		DC:      "http://purl.org/dc/elements/1.1/",
		Media:   "http://search.yahoo.com/mrss/",
		Channel: channel{
			Title:         ch.Title,
			Link:          ch.Link,
			Description:   firstNonEmpty(ch.Description, ch.Title),
			Generator:     "rss-cacher",
			LastBuildDate: built.UTC().Format(time.RFC1123Z),
			TTL:           ch.TTL,
			Self:          atomLink{Href: ch.Self, Rel: "self", Type: "application/rss+xml"},
		},
	}

	if ch.ImageURL != "" {
		doc.Channel.Image = &chanImage{URL: ch.ImageURL, Title: ch.Title, Link: ch.Link}
	}

	for _, it := range items {
		out := item{
			Title:       firstNonEmpty(it.Title, it.URL),
			Link:        it.URL,
			GUID:        guid{Value: it.GUID, Permalink: it.GUID == it.URL},
			Creator:     it.Author,
			Description: it.Summary,
			Content:     cdata{Value: it.ContentHTML},
		}

		if !it.PublishedAt.IsZero() {
			out.PubDate = it.PublishedAt.UTC().Format(time.RFC1123Z)
		}

		if len(it.Images) > 0 {
			out.Thumbnail = &mediaThumb{URL: it.Images[0].URL}
		}

		// a feed item has one enclosure, the first audio or video is the one a player wants
		for _, m := range it.Media {
			if strings.HasPrefix(m.Type, "audio/") || strings.HasPrefix(m.Type, "video/") {
				out.Enclosure = &enclosure{URL: m.URL, Length: m.Length, Type: m.Type}

				break
			}
		}

		doc.Channel.Items = append(doc.Channel.Items, out)
	}

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}

	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")

	return enc.Encode(doc)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}
