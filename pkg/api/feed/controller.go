// Package feed serves the items of a source as an rss feed, the address a feed reader is given.
package feed

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/feedout"
	appLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	appOTEL "github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/go-chi/chi/v5"
)

type Controller struct {
	chiRouter chi.Router
	logger    *slog.Logger
	store     *store.Store
	cfg       *config.Config
	// interval is how often a category is polled, it is the ttl of its feeds
	interval func(category string) time.Duration
}

func New(chiRouter chi.Router, logger *slog.Logger, st *store.Store, cfg *config.Config, interval func(string) time.Duration) *Controller {
	return &Controller{chiRouter: chiRouter, logger: logger, store: st, cfg: cfg, interval: interval}
}

func (c *Controller) RegisterRoutes() {
	c.chiRouter.Get("/feed/{slug}", c.serve)
	c.chiRouter.Head("/feed/{slug}", c.serve)
}

// tokenOf reads the token of the request: the token query parameter, or a bearer token for the readers that can
// send a header.
func tokenOf(r *http.Request) string {
	if t := r.URL.Query().Get("token"); t != "" {
		return t
	}

	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}

	return ""
}

// validToken compares in constant time, so the response time does not tell how much of a token was right.
func validToken(got, want string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (c *Controller) serve(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSuffix(chi.URLParam(r, "slug"), ".xml")

	src, err := c.store.FindSourceBySlug(slug)
	if err != nil || !src.Active {
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			c.logger.ErrorContext(r.Context(), "error finding the source of a feed", slog.Any(appLogger.ErrorKey, err))
		}

		appOTEL.RecordFeedRequest(r.Context(), "unknown", "not_found")
		http.NotFound(w, r)

		return
	}

	// the same answer as an unknown feed, so the names of the sources can't be found out without a token
	if src.AuthRequired && !validToken(tokenOf(r), src.Token) {
		appOTEL.RecordFeedRequest(r.Context(), src.Category, "unauthorized")
		http.NotFound(w, r)

		return
	}

	items, err := c.store.Items(src.ID, c.cfg.FeedItemLimit, 0)
	if err != nil {
		c.logger.ErrorContext(r.Context(), "error finding the items of a feed", slog.Any(appLogger.ErrorKey, err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	built := src.LastSuccessAt
	if built.IsZero() {
		built = src.Updated
	}

	ttl := int(c.interval(src.Category).Minutes())

	var body bytes.Buffer

	channel := feedout.Channel{
		Title:       src.Name,
		Link:        firstNonEmpty(src.SiteURL, "https://"+r.Host),
		Description: src.Description,
		ImageURL:    src.IconURL,
		Self:        scheme(r) + "://" + r.Host + "/feed/" + src.Slug,
		TTL:         max(ttl, 1),
	}

	if err := feedout.Write(&body, channel, items, built); err != nil {
		c.logger.ErrorContext(r.Context(), "error writing a feed", slog.Any(appLogger.ErrorKey, err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	sum := sha256.Sum256(body.Bytes())
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`

	h := w.Header()
	h.Set("Content-Type", "application/rss+xml; charset=utf-8")
	h.Set("ETag", etag)
	// a reader that asks again right away gets a 304, a proxy does not keep a feed that needs a token
	h.Set("Cache-Control", cacheControl(src, max(ttl, 1)))
	h.Set("X-Robots-Tag", "noindex")

	if r.Header.Get("If-None-Match") == etag {
		appOTEL.RecordFeedRequest(r.Context(), src.Category, "not_modified")
		w.WriteHeader(http.StatusNotModified)

		return
	}

	appOTEL.RecordFeedRequest(r.Context(), src.Category, "served")

	if r.Method == http.MethodHead {
		return
	}

	_, _ = w.Write(body.Bytes())
}

func cacheControl(src store.Source, minutes int) string {
	scope := "public"
	if src.AuthRequired {
		scope = "private"
	}

	return scope + ", max-age=" + strconv.Itoa(min(minutes, 5)*60)
}

func scheme(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}

	return "http"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}
