// Package feedfetch fetches a candidate feed URL and validates that its body
// is a well-formed RSS or Atom feed document.
package feedfetch

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/cksidharthan/rss-cacher/pkg/config"
)

// Result is the outcome of a successful fetch: the raw feed bytes exactly as
// returned by the upstream server, plus the content type to replay them
// under.
type Result struct {
	Content     []byte
	ContentType string
}

// Fetch retrieves feedURL and validates that its body is an RSS or Atom feed.
// It rejects non-http(s) schemes and hosts that resolve
// to a private, loopback, link-local, or otherwise non-public IP - including
// on every redirect hop - since feedURL is user-supplied and fetched
// repeatedly by a background scheduler, making it an SSRF vector otherwise.
func Fetch(ctx context.Context, cfg *config.Config, feedURL string) (*Result, error) {
	parsed, err := url.Parse(feedURL)
	if err != nil {
		return nil, fmt.Errorf("invalid feed url: %w", err)
	}

	if err := validateRequestURL(parsed, cfg.FetchAllowPrivateNetworks); err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: cfg.FetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}

			return validateRequestURL(req.URL, cfg.FetchAllowPrivateNetworks)
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build request: %w", err)
	}

	req.Header.Set("User-Agent", cfg.FetchUserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("server returned status code: %d", resp.StatusCode)
	}

	// Read one byte past the limit so an oversized body is rejected outright
	// rather than silently cached truncated.
	body, err := io.ReadAll(io.LimitReader(resp.Body, cfg.FetchMaxContentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if int64(len(body)) > cfg.FetchMaxContentBytes {
		return nil, fmt.Errorf("feed body exceeds the %d byte limit", cfg.FetchMaxContentBytes)
	}

	if err := validateFeed(body); err != nil {
		return nil, err
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/rss+xml; charset=utf-8"
	}

	return &Result{Content: body, ContentType: contentType}, nil
}

// validateRequestURL rejects any URL whose scheme isn't http(s). Unless
// allowPrivateNetworks is set, it also rejects hosts that resolve to a
// non-public IP address.
func validateRequestURL(u *url.URL, allowPrivateNetworks bool) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported url scheme %q: only http and https are allowed", u.Scheme)
	}

	if allowPrivateNetworks {
		return nil
	}

	host := u.Hostname()
	if host == "" {
		return errors.New("url has no host")
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf("failed to resolve host %q: %w", host, err)
	}

	for _, ip := range ips {
		if !isPublicIP(ip) {
			return fmt.Errorf("host %q resolves to a non-public address (%s), which is not allowed", host, ip)
		}
	}

	return nil
}

func isPublicIP(ip net.IP) bool {
	switch {
	case ip.IsLoopback(),
		ip.IsPrivate(),
		ip.IsLinkLocalUnicast(),
		ip.IsLinkLocalMulticast(),
		ip.IsUnspecified(),
		ip.IsMulticast():
		return false
	default:
		return true
	}
}

// ValidationError indicates a response was received from the feed URL but
// its body was not a valid RSS or Atom document. Callers use errors.As to
// distinguish this - a definitive statement about the feed's format - from
// network-level failures (timeouts, DNS, non-2xx, SSRF guard) where the
// feed's format remains unknown.
type ValidationError struct {
	msg string
}

func (e *ValidationError) Error() string { return e.msg }

// validateFeed reports whether body looks like a real feed document: an RSS
// 2.0 <rss><channel> document, or an Atom <feed> document. Both are accepted
// because many "RSS" URLs actually serve Atom under the hood - notably
// Reddit's /r/*.rss endpoints, which return a root <feed> element rather than
// <rss>. RSS 1.0/RDF and JSON Feed are intentionally out of scope.
func validateFeed(body []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(body))

	for {
		token, err := decoder.Token()
		if err != nil {
			return &ValidationError{msg: fmt.Sprintf("response body is not a valid RSS or Atom feed: %s", err)}
		}

		start, ok := token.(xml.StartElement)
		if !ok {
			// Skip the XML prolog, doctype, comments, and any whitespace
			// character data preceding the root element.
			continue
		}

		switch start.Name.Local {
		case "rss", "feed":
			return nil
		default:
			return &ValidationError{msg: fmt.Sprintf("response body is not a valid RSS or Atom feed: expected root element <rss> or <feed>, got <%s>", start.Name.Local)}
		}
	}
}
