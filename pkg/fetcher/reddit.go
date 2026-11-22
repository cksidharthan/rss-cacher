package fetcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

const (
	redditAuthURL  = "https://www.reddit.com/api/v1/access_token"
	redditAPIURL   = "https://oauth.reddit.com"
	redditSiteURL  = "https://www.reddit.com"
	redditPageSize = 50
)

var subredditPattern = regexp.MustCompile(`^[A-Za-z0-9_]{2,21}$`)

// reddit reads the new posts of a subreddit through the api of reddit. The api needs an app, its credentials are
// in the config, and allows about a hundred requests a minute, so polling every 30 seconds fits many subreddits.
type reddit struct {
	creds  CredsFunc
	client *client

	mu          sync.Mutex
	token       string
	tokenExpiry time.Time
	// tokenFor is the id and secret the token was made with, a token of other credentials is not used
	tokenFor string
	// blockedUntil is when the api may be asked again, after it said the rate limit is used up
	blockedUntil time.Time
}

// CredsFunc returns the credentials of the reddit api as they are now, they can be changed in the ui at any time.
type CredsFunc func() (clientID, clientSecret, userAgent string)

func newReddit(cfg *config.Config, creds CredsFunc) *reddit {
	return &reddit{
		creds:  creds,
		client: newClient(cfg.RedditUserAgent, cfg.PollTimeout, cfg.FetchMaxBodyBytes),
	}
}

// Verifier is a fetcher that can check its credentials.
type Verifier interface {
	// Verify asks the source for a token, an error says what is wrong with the credentials.
	Verify(ctx context.Context) error
}

func (f *reddit) Verify(ctx context.Context) error {
	if _, err := f.accessToken(ctx); err != nil {
		return err
	}

	return nil
}

// subreddit is the name in what the user typed: r/name, /r/name, an address, or the name.
func subreddit(target string) (string, error) {
	t := strings.TrimSpace(target)

	if strings.Contains(t, "://") || strings.Contains(t, "reddit.com") {
		raw, err := normalizeURL(t)
		if err != nil {
			return "", err
		}

		u, _ := url.Parse(raw)
		t = u.Path
	}

	t = strings.TrimSuffix(strings.Trim(t, "/"), ".rss")
	t = strings.TrimPrefix(t, "r/")
	t, _, _ = strings.Cut(t, "/")

	if !subredditPattern.MatchString(t) {
		return "", fmt.Errorf("%w: enter a subreddit like r/golang", ErrInvalidTarget)
	}

	return t, nil
}

func (f *reddit) Prepare(ctx context.Context, target string) (Prepared, error) {
	name, err := subreddit(target)
	if err != nil {
		return Prepared{}, err
	}

	var about struct {
		Data struct {
			Title             string `json:"title"`
			PublicDescription string `json:"public_description"`
			CommunityIcon     string `json:"community_icon"`
			IconImg           string `json:"icon_img"`
		} `json:"data"`
	}

	if err := f.getJSON(ctx, "/r/"+name+"/about?raw_json=1", &about); err != nil {
		return Prepared{}, err
	}

	icon := firstNonEmpty(about.Data.CommunityIcon, about.Data.IconImg)
	if i := strings.Index(icon, "?"); i > 0 {
		icon = icon[:i]
	}

	return Prepared{
		Target:      name,
		ResolvedURL: redditAPIURL + "/r/" + name + "/new",
		Name:        "r/" + name,
		SiteURL:     redditSiteURL + "/r/" + name + "/",
		IconURL:     absolute("", icon),
		Description: firstNonEmpty(about.Data.PublicDescription, about.Data.Title),
	}, nil
}

func (f *reddit) Fetch(ctx context.Context, src store.Source) (*Result, error) {
	name, err := subreddit(src.Target)
	if err != nil {
		return nil, err
	}

	var listing struct {
		Data struct {
			Children []struct {
				Data redditPost `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}

	if err := f.getJSON(ctx, fmt.Sprintf("/r/%s/new?limit=%d&raw_json=1", name, redditPageSize), &listing); err != nil {
		return nil, err
	}

	items := make([]store.Item, 0, len(listing.Data.Children))
	for _, child := range listing.Data.Children {
		items = append(items, child.Data.item())
	}

	return &Result{Items: items}, nil
}

// token returns an access token of the app, a new one when the last is about to expire.
func (f *reddit) accessToken(ctx context.Context) (string, error) {
	clientID, clientSecret, userAgent := f.creds()
	if clientID == "" || clientSecret == "" {
		return "", fmt.Errorf("%w: add the reddit credentials in the settings", ErrNotConfigured)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.token != "" && f.tokenFor == clientID+":"+clientSecret && time.Now().Add(time.Minute).Before(f.tokenExpiry) {
		return f.token, nil
	}

	form := url.Values{"grant_type": {"client_credentials"}}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, redditAuthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("error making the token request: %w", err)
	}

	req.SetBasicAuth(clientID, clientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)

	res, err := f.client.do(req)
	if err != nil {
		var status *StatusError
		if errors.As(err, &status) && (status.Code == http.StatusUnauthorized || status.Code == http.StatusForbidden) {
			return "", errors.New("reddit refused the credentials, check the client id and secret")
		}

		return "", fmt.Errorf("error getting the reddit token: %w", err)
	}

	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}

	if err := json.Unmarshal(res.Body, &body); err != nil || body.AccessToken == "" {
		return "", fmt.Errorf("reddit gave no token: %s", body.Error)
	}

	f.token = body.AccessToken
	f.tokenFor = clientID + ":" + clientSecret
	f.tokenExpiry = time.Now().Add(time.Duration(body.ExpiresIn) * time.Second)

	return f.token, nil
}

// getJSON asks the api for a path and reads the answer. It keeps to the rate limit the api reports: when it is
// used up, nothing is sent until the window is over.
func (f *reddit) getJSON(ctx context.Context, apiPath string, into any) error {
	f.mu.Lock()
	blocked := time.Until(f.blockedUntil)
	f.mu.Unlock()

	if blocked > 0 {
		return &RateLimitedError{RetryAfter: blocked}
	}

	token, err := f.accessToken(ctx)
	if err != nil {
		return err
	}

	_, _, userAgent := f.creds()

	res, err := f.client.get(ctx, redditAPIURL+apiPath, map[string]string{
		"User-Agent":    userAgent,
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
	})
	if err != nil {
		var limited *RateLimitedError
		if errors.As(err, &limited) {
			f.block(limited.RetryAfter)
		}

		var status *StatusError
		if errors.As(err, &status) {
			switch status.Code {
			case http.StatusNotFound:
				return fmt.Errorf("%w: that subreddit does not exist", ErrInvalidTarget)
			case http.StatusForbidden:
				return fmt.Errorf("%w: that subreddit is private or banned", ErrInvalidTarget)
			case http.StatusUnauthorized:
				f.mu.Lock()
				f.token = ""
				f.mu.Unlock()
			}
		}

		return err
	}

	// the window is used up, wait for it to reset instead of getting a 429
	if res.RateRemaining >= 0 && res.RateRemaining < 2 {
		f.block(res.RateReset)
	}

	if err := json.Unmarshal(res.Body, into); err != nil {
		return fmt.Errorf("error reading the answer of reddit: %w", err)
	}

	return nil
}

func (f *reddit) block(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.blockedUntil = time.Now().Add(d)
}

type redditPost struct {
	Name          string  `json:"name"`
	Title         string  `json:"title"`
	Author        string  `json:"author"`
	Subreddit     string  `json:"subreddit"`
	Selftext      string  `json:"selftext"`
	SelftextHTML  string  `json:"selftext_html"`
	URL           string  `json:"url"`
	Permalink     string  `json:"permalink"`
	Domain        string  `json:"domain"`
	IsSelf        bool    `json:"is_self"`
	IsVideo       bool    `json:"is_video"`
	IsGallery     bool    `json:"is_gallery"`
	Over18        bool    `json:"over_18"`
	Score         int     `json:"score"`
	NumComments   int     `json:"num_comments"`
	CreatedUTC    float64 `json:"created_utc"`
	LinkFlairText string  `json:"link_flair_text"`
	PostHint      string  `json:"post_hint"`
	Preview       struct {
		Images []struct {
			Source struct {
				URL string `json:"url"`
			} `json:"source"`
		} `json:"images"`
	} `json:"preview"`
	Media struct {
		RedditVideo struct {
			FallbackURL string `json:"fallback_url"`
		} `json:"reddit_video"`
	} `json:"media"`
	GalleryData struct {
		Items []struct {
			MediaID string `json:"media_id"`
			Caption string `json:"caption"`
		} `json:"items"`
	} `json:"gallery_data"`
	MediaMetadata map[string]struct {
		Status string `json:"status"`
		S      struct {
			U   string `json:"u"`
			GIF string `json:"gif"`
		} `json:"s"`
	} `json:"media_metadata"`
}

var imageURL = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp)(\?.*)?$`)

// item makes the content of a post: its text, its pictures and video, the link it shares and who posted it.
func (p redditPost) item() store.Item {
	permalink := redditSiteURL + p.Permalink

	var (
		b      strings.Builder
		images []store.Image
		media  []store.Media
		links  = []store.Link{{URL: permalink, Title: "Comments"}}
	)

	if p.SelftextHTML != "" {
		// the markup of a self post, from the users of reddit
		clean := sanitize(p.SelftextHTML)
		b.WriteString(clean)

		more, moreLinks := extract(clean, permalink)
		for _, img := range more {
			images = appendUniqueImage(images, img)
		}

		links = mergeLinks(links, moreLinks)
	}

	switch {
	case p.IsGallery:
		for _, entry := range p.GalleryData.Items {
			meta, ok := p.MediaMetadata[entry.MediaID]
			if !ok || meta.Status != "valid" {
				continue
			}

			u := absolute("", firstNonEmpty(meta.S.GIF, meta.S.U))
			if u == "" {
				continue
			}

			images = appendUniqueImage(images, store.Image{URL: u, Alt: entry.Caption})
			fmt.Fprintf(&b, `<p><img src="%s" alt="%s"></p>`, esc(u), esc(entry.Caption))
		}
	case p.IsVideo && p.Media.RedditVideo.FallbackURL != "":
		u := absolute("", p.Media.RedditVideo.FallbackURL)
		media = append(media, store.Media{URL: u, Type: "video/mp4"})
		fmt.Fprintf(&b, `<p><video controls src="%s"></video></p>`, esc(u))
	case !p.IsSelf && (p.PostHint == "image" || imageURL.MatchString(p.URL)):
		u := absolute("", p.URL)
		images = appendUniqueImage(images, store.Image{URL: u, Alt: p.Title})
		fmt.Fprintf(&b, `<p><img src="%s" alt="%s"></p>`, esc(u), esc(p.Title))
	case !p.IsSelf:
		if len(p.Preview.Images) > 0 {
			if u := absolute("", p.Preview.Images[0].Source.URL); u != "" {
				images = appendUniqueImage(images, store.Image{URL: u, Alt: p.Title})
				fmt.Fprintf(&b, `<p><a href="%s"><img src="%s" alt="%s"></a></p>`, esc(p.URL), esc(u), esc(p.Title))
			}
		}

		if u := absolute("", p.URL); u != "" {
			links = append([]store.Link{{URL: u, Title: p.Domain}}, links...)
			fmt.Fprintf(&b, `<p><a href="%s">%s</a></p>`, esc(u), esc(p.Domain))
		}
	}

	fmt.Fprintf(&b, `<p>submitted by <a href="%s/user/%s">u/%s</a> in <a href="%s/r/%s">r/%s</a> · %d points · <a href="%s">%d comments</a></p>`,
		redditSiteURL, esc(p.Author), esc(p.Author), redditSiteURL, esc(p.Subreddit), esc(p.Subreddit), p.Score, esc(permalink), p.NumComments)

	title := html.UnescapeString(p.Title)
	if p.LinkFlairText != "" {
		title = "[" + html.UnescapeString(p.LinkFlairText) + "] " + title
	}

	summary := textOf(p.SelftextHTML)
	if summary == "" {
		summary = title
	}

	return store.Item{
		GUID:        p.Name,
		Title:       title,
		URL:         permalink,
		Author:      "u/" + p.Author,
		Summary:     summary,
		ContentHTML: b.String(),
		Images:      images,
		Links:       links,
		Media:       media,
		PublishedAt: time.Unix(int64(p.CreatedUTC), 0).UTC(),
		Extra: map[string]any{
			"subreddit":    p.Subreddit,
			"score":        p.Score,
			"num_comments": p.NumComments,
			"nsfw":         p.Over18,
			"domain":       p.Domain,
			"flair":        p.LinkFlairText,
			"post_id":      path.Base(strings.TrimSuffix(p.Permalink, "/")),
		},
	}
}
