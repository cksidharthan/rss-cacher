// Package settings has the settings an admin changes in the ui. Each falls back to the environment when it is not set
// there, so a deployment can still be configured with env vars alone.
package settings

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/secrets"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

const (
	keyRedditClientID     = "reddit_client_id"
	keyRedditClientSecret = "reddit_client_secret" //nolint:gosec // the name of a setting, not a secret
	keyRedditUserAgent    = "reddit_user_agent"
	keyRegistrationOpen   = "registration_open"
)

type Service struct {
	store *store.Store
	key   secrets.Key
	cfg   *config.Config
}

func New(st *store.Store, key secrets.Key, cfg *config.Config) *Service {
	return &Service{store: st, key: key, cfg: cfg}
}

// RedditCreds are what the reddit api is used with.
type RedditCreds struct {
	ClientID     string
	ClientSecret string
	UserAgent    string
}

// Configured is whether there is enough to ask the api.
func (c RedditCreds) Configured() bool { return c.ClientID != "" && c.ClientSecret != "" }

// RedditStatus is what the settings page shows of the credentials. The secret is never shown.
type RedditStatus struct {
	Configured bool
	// Source is where the credentials come from: "ui", "environment" or "" when there are none
	Source    string
	ClientID  string
	UserAgent string
}

// RedditCreds returns the credentials: the ones saved in the ui, else the ones of the environment.
func (s *Service) RedditCreds() (RedditCreds, string, error) {
	id, hasID, err := s.store.Setting(keyRedditClientID)
	if err != nil {
		return RedditCreds{}, "", err
	}

	sealed, hasSecret, err := s.store.Setting(keyRedditClientSecret)
	if err != nil {
		return RedditCreds{}, "", err
	}

	agent, _, err := s.store.Setting(keyRedditUserAgent)
	if err != nil {
		return RedditCreds{}, "", err
	}

	if agent == "" {
		agent = s.cfg.RedditUserAgent
	}

	if hasID && hasSecret && id != "" {
		secret, err := s.key.Open(sealed)
		if err != nil {
			return RedditCreds{}, "", fmt.Errorf("error reading the saved reddit secret: %w", err)
		}

		return RedditCreds{ClientID: id, ClientSecret: secret, UserAgent: agent}, "ui", nil
	}

	env := RedditCreds{ClientID: s.cfg.RedditClientID, ClientSecret: s.cfg.RedditClientSecret, UserAgent: agent}
	if env.Configured() {
		return env, "environment", nil
	}

	return RedditCreds{UserAgent: agent}, "", nil
}

// Creds is RedditCreds for the fetcher, which can not do anything about an error: there are no credentials then.
func (s *Service) Creds() (id, secret, userAgent string) {
	creds, _, err := s.RedditCreds()
	if err != nil {
		return "", "", s.cfg.RedditUserAgent
	}

	return creds.ClientID, creds.ClientSecret, creds.UserAgent
}

func (s *Service) RedditStatus() (RedditStatus, error) {
	creds, source, err := s.RedditCreds()
	if err != nil {
		return RedditStatus{}, err
	}

	return RedditStatus{Configured: creds.Configured(), Source: source, ClientID: creds.ClientID, UserAgent: creds.UserAgent}, nil
}

var ErrIncomplete = errors.New("enter both the client id and the client secret")

// SaveReddit stores the credentials. An empty secret keeps the one that is saved, so the id or the user agent can
// be changed without typing it again.
func (s *Service) SaveReddit(id, secret, userAgent string) error {
	id, secret, userAgent = strings.TrimSpace(id), strings.TrimSpace(secret), strings.TrimSpace(userAgent)

	sealed, hasSecret, err := s.store.Setting(keyRedditClientSecret)
	if err != nil {
		return err
	}

	if id == "" || (secret == "" && !hasSecret) {
		return ErrIncomplete
	}

	if secret != "" {
		if sealed, err = s.key.Seal(secret); err != nil {
			return err
		}
	}

	for key, value := range map[string]string{keyRedditClientID: id, keyRedditClientSecret: sealed, keyRedditUserAgent: userAgent} {
		if err := s.store.SetSetting(key, value); err != nil {
			return err
		}
	}

	return nil
}

// ClearReddit removes the saved credentials, the ones of the environment are used again if there are any.
func (s *Service) ClearReddit() error {
	for _, key := range []string{keyRedditClientID, keyRedditClientSecret, keyRedditUserAgent} {
		if err := s.store.DeleteSetting(key); err != nil {
			return err
		}
	}

	return nil
}

// RegistrationOpen is whether accounts besides the first can be made. The setting of the admin wins over the
// environment, which is only the default.
func (s *Service) RegistrationOpen() (bool, error) {
	value, ok, err := s.store.Setting(keyRegistrationOpen)
	if err != nil {
		return false, err
	}

	if !ok {
		return s.cfg.RegistrationOpen, nil
	}

	return value == "1", nil
}

func (s *Service) SetRegistrationOpen(open bool) error {
	value := "0"
	if open {
		value = "1"
	}

	return s.store.SetSetting(keyRegistrationOpen, value)
}
