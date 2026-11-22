package fetcher

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/microcosm-cc/bluemonday"
	xhtml "golang.org/x/net/html"
)

var (
	policyOnce sync.Once
	policy     *bluemonday.Policy
)

// sanitize removes everything from html that can run or phone home, and keeps the formatting, images and links.
func sanitize(raw string) string {
	policyOnce.Do(func() {
		policy = bluemonday.UGCPolicy()
		policy.AddTargetBlankToFullyQualifiedLinks(true)
		policy.RequireNoReferrerOnLinks(true)
	})

	return policy.Sanitize(raw)
}

var spaces = regexp.MustCompile(`\s+`)

// textOf is the text of html, without markup.
func textOf(raw string) string {
	text := bluemonday.StrictPolicy().Sanitize(raw)

	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(text), " "))
}

// extract finds the images and the links in html. Relative addresses are resolved against base.
func extract(raw, base string) ([]store.Image, []store.Link) {
	doc, err := xhtml.Parse(strings.NewReader(raw))
	if err != nil {
		return nil, nil
	}

	var (
		images []store.Image
		links  []store.Link
		walk   func(n *xhtml.Node)
	)

	seen := map[string]bool{}

	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "img":
				if u := absolute(base, attr(n, "src")); u != "" && !seen["i"+u] {
					seen["i"+u] = true
					images = append(images, store.Image{URL: u, Alt: attr(n, "alt")})
				}
			case "a":
				if u := absolute(base, attr(n, "href")); u != "" && !seen["l"+u] {
					seen["l"+u] = true
					links = append(links, store.Link{URL: u, Title: strings.TrimSpace(nodeText(n))})
				}
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	return images, links
}

func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}

	return ""
}

func nodeText(n *xhtml.Node) string {
	if n.Type == xhtml.TextNode {
		return n.Data
	}

	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(nodeText(c))
	}

	return b.String()
}

// absolute resolves ref against base, empty when the result is not an http(s) address.
func absolute(base, ref string) string {
	ref = strings.TrimSpace(html.UnescapeString(ref))
	if ref == "" {
		return ""
	}

	r, err := url.Parse(ref)
	if err != nil {
		return ""
	}

	if base != "" {
		if b, err := url.Parse(base); err == nil {
			r = b.ResolveReference(r)
		}
	}

	if r.Scheme != "http" && r.Scheme != "https" {
		return ""
	}

	return r.String()
}

// appendUniqueImage adds an image when its address is not in the list yet.
func appendUniqueImage(images []store.Image, img store.Image) []store.Image {
	if img.URL == "" {
		return images
	}

	for _, i := range images {
		if i.URL == img.URL {
			return images
		}
	}

	return append(images, img)
}

// esc escapes text for html.
func esc(s string) string { return html.EscapeString(s) }
