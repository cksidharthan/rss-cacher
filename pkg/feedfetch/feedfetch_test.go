package feedfetch_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/feedfetch"
)

const validRSS = `<?xml version="1.0"?>
<rss version="2.0"><channel><title>Test Feed</title><link>https://example.com</link><description>desc</description>
<item><title>Item 1</title><link>https://example.com/1</link></item>
</channel></rss>`

// testConfig allows loopback hosts since httptest.NewServer always binds to
// 127.0.0.1 - the SSRF guard itself is exercised separately below with the
// default (protected) settings.
func testConfig() *config.Config {
	return &config.Config{
		FetchTimeout:              5 * time.Second,
		FetchMaxContentBytes:      1024 * 1024,
		FetchUserAgent:            "rss-cacher-test",
		FetchAllowPrivateNetworks: true,
	}
}

func TestFetch(t *testing.T) {
	t.Run("Fetch - Happy Path", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(validRSS))
		}))
		defer server.Close()

		result, err := feedfetch.Fetch(context.Background(), testConfig(), server.URL)
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}

		if string(result.Content) != validRSS {
			t.Fatalf("Expected content to match the response body, got %q", result.Content)
		}

		if result.ContentType != "application/rss+xml" {
			t.Fatalf("Expected content type to be application/rss+xml, got %q", result.ContentType)
		}
	})

	t.Run("Fetch - Not RSS", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`<html><body>not a feed</body></html>`))
		}))
		defer server.Close()

		_, err := feedfetch.Fetch(context.Background(), testConfig(), server.URL)
		if err == nil {
			t.Fatal("Expected error for non-RSS body, got nil")
		}
	})

	t.Run("Fetch - Non-2xx Status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		_, err := feedfetch.Fetch(context.Background(), testConfig(), server.URL)
		if err == nil {
			t.Fatal("Expected error for 404 response, got nil")
		}
	})

	t.Run("Fetch - Body Too Large", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(validRSS))
		}))
		defer server.Close()

		cfg := testConfig()
		cfg.FetchMaxContentBytes = 4

		_, err := feedfetch.Fetch(context.Background(), cfg, server.URL)
		if err == nil {
			t.Fatal("Expected error for oversized body, got nil")
		}
	})

	t.Run("Fetch - Rejects Loopback Host (SSRF guard)", func(t *testing.T) {
		cfg := testConfig()
		cfg.FetchAllowPrivateNetworks = false

		_, err := feedfetch.Fetch(context.Background(), cfg, "http://127.0.0.1:9999/feed.rss")
		if err == nil {
			t.Fatal("Expected error for loopback host, got nil")
		}
	})

	t.Run("Fetch - Rejects Non-HTTP Scheme", func(t *testing.T) {
		_, err := feedfetch.Fetch(context.Background(), testConfig(), "file:///etc/passwd")
		if err == nil {
			t.Fatal("Expected error for non-http(s) scheme, got nil")
		}
	})
}
