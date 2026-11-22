package fetcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// client is an http client with the settings every fetch shares.
type client struct {
	http      *http.Client
	userAgent string
	maxBytes  int64
}

func newClient(userAgent string, timeout time.Duration, maxBytes int64) *client {
	return &client{
		http:      &http.Client{Timeout: timeout},
		userAgent: userAgent,
		maxBytes:  maxBytes,
	}
}

// StatusError is an answer that is not a success.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("the server answered with status %d", e.Code)
}

type response struct {
	Body         []byte
	NotModified  bool
	ETag         string
	LastModified string
	// RateRemaining and RateReset are the rate limit headers of reddit, -1 when they are not there
	RateRemaining float64
	RateReset     time.Duration
}

// get downloads the url. Headers are added to the request, a 304 is not an error.
func (c *client) get(ctx context.Context, rawURL string, headers map[string]string) (*response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("error making the request: %w", err)
	}

	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/atom+xml, application/rss+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")

	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	return c.do(req)
}

func (c *client) do(req *http.Request) (*response, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error fetching %s: %w", req.URL.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		return &response{NotModified: true, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}, nil
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimitedError{RetryAfter: retryAfter(resp)}
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &StatusError{Code: resp.StatusCode}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("error reading the response: %w", err)
	}

	if int64(len(body)) > c.maxBytes {
		return nil, errors.New("the response is too big")
	}

	remaining, err := strconv.ParseFloat(resp.Header.Get("X-Ratelimit-Remaining"), 64)
	if err != nil {
		remaining = -1
	}

	reset, _ := strconv.Atoi(resp.Header.Get("X-Ratelimit-Reset"))

	return &response{
		Body:          body,
		ETag:          resp.Header.Get("ETag"),
		LastModified:  resp.Header.Get("Last-Modified"),
		RateRemaining: remaining,
		RateReset:     time.Duration(reset) * time.Second,
	}, nil
}

// retryAfter reads how long the server wants to be left alone, a minute when it does not say.
func retryAfter(resp *http.Response) time.Duration {
	for _, header := range []string{"Retry-After", "X-Ratelimit-Reset"} {
		if secs, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get(header))); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}

	return time.Minute
}

// normalizeURL makes an http(s) url of what the user typed.
func normalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: the address is empty", ErrInvalidTarget)
	}

	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("%w: it must be an http or https address", ErrInvalidTarget)
	}

	return u.String(), nil
}
