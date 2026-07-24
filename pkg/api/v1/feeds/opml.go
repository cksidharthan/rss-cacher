package feeds

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// opmlDocument is the root of an OPML document, used for both export
// (marshaling) and import (unmarshaling).
type opmlDocument struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Head    opmlHead `xml:"head"`
	Body    opmlBody `xml:"body"`
}

type opmlHead struct {
	Title string `xml:"title,omitempty"`
}

type opmlBody struct {
	Outlines []opmlOutline `xml:"outline"`
}

type opmlOutline struct {
	Text     string        `xml:"text,attr"`
	Title    string        `xml:"title,attr,omitempty"`
	Type     string        `xml:"type,attr,omitempty"`
	XMLURL   string        `xml:"xmlUrl,attr,omitempty"`
	Outlines []opmlOutline `xml:"outline,omitempty"`
}

// flatOutline is a single feed reference extracted from a (possibly nested)
// OPML outline tree.
type flatOutline struct {
	text   string
	title  string
	xmlURL string
}

// flattenOutlines walks outlines (which may nest "folder" outlines with no
// xmlUrl of their own, per the OPML convention) and collects every entry
// that references a feed.
func flattenOutlines(outlines []opmlOutline) []flatOutline {
	var flat []flatOutline

	for _, outline := range outlines {
		if xmlURL := strings.TrimSpace(outline.XMLURL); xmlURL != "" {
			flat = append(flat, flatOutline{text: outline.Text, title: outline.Title, xmlURL: xmlURL})
		}

		flat = append(flat, flattenOutlines(outline.Outlines)...)
	}

	return flat
}

var slugInvalidRunRe = regexp.MustCompile(`[^a-z0-9]+`)

// slugify lowercases s and collapses every run of characters outside
// [a-z0-9] into a single hyphen, matching the feeds.name field's validation
// pattern.
func slugify(s string) string {
	s = slugInvalidRunRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-")

	if len(s) > 128 {
		s = strings.Trim(s[:128], "-")
	}

	return s
}

// candidateName derives a name slug for outline, preferring its title/text
// attributes and falling back to the feed URL's hostname, then a generic
// placeholder.
func candidateName(outline flatOutline) string {
	if slug := slugify(outline.title); slug != "" {
		return slug
	}

	if slug := slugify(outline.text); slug != "" {
		return slug
	}

	if parsed, err := url.Parse(outline.xmlURL); err == nil {
		if slug := slugify(parsed.Hostname()); slug != "" {
			return slug
		}
	}

	return "feed"
}

// uniqueSlug returns base, or base suffixed with an incrementing number, such
// that the result isn't already present in used.
func uniqueSlug(base string, used map[string]bool) string {
	if !used[base] {
		return base
	}

	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !used[candidate] {
			return candidate
		}
	}
}
