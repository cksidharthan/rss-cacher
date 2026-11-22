// Package handlers serves the pages of the application: login, and the management of the sources.
package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/backup"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/fetcher"
	appLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	"github.com/cksidharthan/rss-cacher/pkg/middlewares"
	appOTEL "github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/cksidharthan/rss-cacher/pkg/settings"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/cksidharthan/rss-cacher/pkg/ui/components"
	"github.com/cksidharthan/rss-cacher/pkg/ui/pages"
	"github.com/cksidharthan/rss-cacher/pkg/ui/static"
	"github.com/go-chi/chi/v5"
	"github.com/pocketbase/pocketbase/core"
)

const (
	AuthCookieName    = "rss_cacher_auth"
	rememberMeMaxAge  = 30 * 24 * time.Hour
	minPasswordLength = 8
	itemsPageSize     = 50
	// maxImportBytes is the biggest backup that is accepted
	maxImportBytes = 128 << 20

	loginErrorTitle    = "Login error"
	registerErrorTitle = "Registration error"
)

type Handler struct {
	chiRouter chi.Router
	logger    *slog.Logger
	pbApp     core.App
	store     *store.Store
	cfg       *config.Config
	fetchers  fetcher.Set
	scheduler *scheduler.Scheduler
	settings  *settings.Service
}

func New(chiRouter chi.Router, logger *slog.Logger, pbApp core.App, cfg *config.Config, fetchers fetcher.Set, sched *scheduler.Scheduler, appSettings *settings.Service) *Handler {
	return &Handler{
		chiRouter: chiRouter,
		logger:    logger,
		pbApp:     pbApp,
		store:     store.New(pbApp),
		cfg:       cfg,
		fetchers:  fetchers,
		scheduler: sched,
		settings:  appSettings,
	}
}

func (h *Handler) RegisterRoutes() {
	h.chiRouter.Handle("/static/*", http.StripPrefix("/static/", http.FileServerFS(static.FS)))

	h.chiRouter.Get("/login", h.loginPage)
	h.chiRouter.Post("/login", h.login)
	h.chiRouter.Get("/register", h.registerPage)
	h.chiRouter.Post("/register", h.register)

	h.chiRouter.Group(func(r chi.Router) {
		r.Use(middlewares.Authenticated(h.pbApp, AuthCookieName))

		r.Get("/", h.home)
		r.Get("/sources/{id}", h.sourcePage)
		r.Post("/sources", h.addSource)
		r.Post("/sources/{id}/auth", h.setAuth)
		r.Post("/sources/{id}/token", h.rotateToken)
		r.Post("/sources/{id}/active", h.setActive)
		r.Post("/sources/{id}/refresh", h.refresh)
		r.Delete("/sources/{id}", h.deleteSource)
		r.Post("/logout", h.logout)

		// the settings are the admin's
		r.Group(func(r chi.Router) {
			r.Use(h.adminOnly)

			r.Get("/settings", h.settingsPage)
			r.Post("/settings/registration", h.setRegistration)
			r.Post("/settings/reddit", h.saveReddit)
			r.Post("/settings/reddit/clear", h.clearReddit)
			r.Get("/settings/export", h.exportData)
			r.Post("/settings/import", h.importData)
		})
	})
}

func (h *Handler) logError(r *http.Request, message string, err error) {
	appOTEL.RecordError(r.Context(), err)
	h.logger.ErrorContext(r.Context(), message, slog.Any(appLogger.ErrorKey, err))
}

// toast sends a toast to the toast container through an htmx out of band swap. It answers 200, as htmx does not swap
// 4xx responses.
func (h *Handler) toast(w http.ResponseWriter, r *http.Request, variant components.ToastVariant, title, msg string) {
	// only the toast is wanted, the element that made the request stays as it is
	w.Header().Set("HX-Reswap", "none")
	_ = components.ToastOOB(components.ToastProps{Variant: variant, Title: title, Message: msg}).Render(r.Context(), w)
}

func htmxRedirect(w http.ResponseWriter, to string) {
	w.Header().Set("HX-Redirect", to)
	w.WriteHeader(http.StatusOK)
}

// ---- authentication ----

// canRegister is whether an account can be made: always for the first one, which becomes the admin, after that
// when the admin has registration open.
func (h *Handler) canRegister() bool {
	n, err := h.store.UserCount()
	if err != nil {
		return false
	}

	if n == 0 {
		return true
	}

	open, err := h.settings.RegistrationOpen()

	return err == nil && open
}

// adminOnly lets the admin through, anyone else gets a 403.
func (h *Handler) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := middlewares.UserFromContext(r.Context()); user == nil || !user.GetBool("is_admin") {
			if r.Header.Get("HX-Request") == "true" {
				h.toast(w, r, components.ToastError, "", "Only the admin can do that.")

				return
			}

			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (h *Handler) loginPage(w http.ResponseWriter, r *http.Request) {
	_ = pages.Login(h.canRegister()).Render(r.Context(), w)
}

func (h *Handler) registerPage(w http.ResponseWriter, r *http.Request) {
	if !h.canRegister() {
		http.Redirect(w, r, "/login", http.StatusSeeOther)

		return
	}

	n, _ := h.store.UserCount()
	_ = pages.Register(n == 0).Render(r.Context(), w)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		appOTEL.RecordLogin(r.Context(), "invalid_request")
		h.toast(w, r, components.ToastError, loginErrorTitle, "Invalid request.")

		return
	}

	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	remember := r.PostFormValue("remember") != ""

	record, err := h.pbApp.FindAuthRecordByEmail(db.UsersCollection, email)
	// the same message for unknown email and wrong password, so accounts can't be enumerated.
	if err != nil || !h.validPassword(r, record, password) {
		appOTEL.RecordLogin(r.Context(), "invalid_credentials")
		h.logger.WarnContext(r.Context(), "login failed")
		h.toast(w, r, components.ToastError, loginErrorTitle, "Invalid email or password.")

		return
	}

	middlewares.NoteUser(r.Context(), record.Id)

	if err := h.startSession(w, r, record, remember); err != nil {
		appOTEL.RecordLogin(r.Context(), appOTEL.ResultError)
		h.logError(r, "error starting session", err)
		h.toast(w, r, components.ToastError, loginErrorTitle, "Something went wrong, please try again.")

		return
	}

	appOTEL.RecordLogin(r.Context(), appOTEL.ResultSuccess)
	h.logger.InfoContext(r.Context(), "user logged in", slog.String(appLogger.UserIDKey, record.Id))
	htmxRedirect(w, "/")
}

// validPassword checks the password of the user. Hashing is the slowest step of a login, so it has a span of its own.
func (h *Handler) validPassword(r *http.Request, record *core.Record, password string) bool {
	_, span := appOTEL.StartNewSpanWithName(r.Context(), "auth.validate_password")
	defer span.End()

	return record.ValidatePassword(password)
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	if !h.canRegister() {
		appOTEL.RecordRegistration(r.Context(), "closed")
		h.toast(w, r, components.ToastError, registerErrorTitle, "Registration is closed.")

		return
	}

	if err := r.ParseForm(); err != nil {
		appOTEL.RecordRegistration(r.Context(), "invalid_request")
		h.toast(w, r, components.ToastError, registerErrorTitle, "Invalid request.")

		return
	}

	name := strings.TrimSpace(r.PostFormValue("name"))
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")

	if _, err := mail.ParseAddress(email); err != nil {
		appOTEL.RecordRegistration(r.Context(), "invalid_email")
		h.toast(w, r, components.ToastError, registerErrorTitle, "Please enter a valid email address.")

		return
	}

	if len(password) < minPasswordLength {
		appOTEL.RecordRegistration(r.Context(), "weak_password")
		h.toast(w, r, components.ToastError, registerErrorTitle, fmt.Sprintf("Password must be at least %d characters.", minPasswordLength))

		return
	}

	if _, err := h.pbApp.FindAuthRecordByEmail(db.UsersCollection, email); err == nil {
		appOTEL.RecordRegistration(r.Context(), "email_taken")
		h.toast(w, r, components.ToastError, registerErrorTitle, "An account with this email already exists.")

		return
	}

	collection, err := h.pbApp.FindCollectionByNameOrId(db.UsersCollection)
	if err != nil {
		appOTEL.RecordRegistration(r.Context(), appOTEL.ResultError)
		h.logError(r, "error finding users collection", err)
		h.toast(w, r, components.ToastError, registerErrorTitle, "Something went wrong, please try again.")

		return
	}

	record := core.NewRecord(collection)
	record.SetEmail(email)
	record.SetPassword(password)
	record.Set("name", name)

	// the first account is the admin
	count, err := h.store.UserCount()
	if err != nil {
		appOTEL.RecordRegistration(r.Context(), appOTEL.ResultError)
		h.logError(r, "error counting the users", err)
		h.toast(w, r, components.ToastError, registerErrorTitle, "Something went wrong, please try again.")

		return
	}

	record.Set("is_admin", count == 0)

	if err := h.pbApp.Save(record); err != nil {
		appOTEL.RecordRegistration(r.Context(), appOTEL.ResultError)
		h.logError(r, "error creating user", err)
		h.toast(w, r, components.ToastError, registerErrorTitle, "Could not create the account, please check your details.")

		return
	}

	appOTEL.RecordRegistration(r.Context(), appOTEL.ResultSuccess)
	middlewares.NoteUser(r.Context(), record.Id)
	h.logger.InfoContext(r.Context(), "user registered", slog.String(appLogger.UserIDKey, record.Id), slog.Bool("admin", record.GetBool("is_admin")))

	if err := h.startSession(w, r, record, false); err != nil {
		h.logError(r, "error starting session", err)
		htmxRedirect(w, "/login")

		return
	}

	htmxRedirect(w, "/")
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	appOTEL.RecordLogout(r.Context())

	http.SetCookie(w, &http.Cookie{Name: AuthCookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	htmxRedirect(w, "/login")
}

// startSession issues a pocketbase auth token and stores it in an http only cookie.
// Without remember me the cookie is a session cookie.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, record *core.Record, remember bool) error {
	token, err := record.NewAuthToken()
	if err != nil {
		return fmt.Errorf("error creating auth token: %w", err)
	}

	cookie := &http.Cookie{
		Name:     AuthCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	}
	if remember {
		cookie.MaxAge = int(rememberMeMaxAge.Seconds())
	}

	http.SetCookie(w, cookie)

	return nil
}

// ---- sources ----

// baseURL is the address the feeds are served on.
func (h *Handler) baseURL(r *http.Request) string {
	if h.cfg.PublicURL != "" {
		return strings.TrimRight(h.cfg.PublicURL, "/")
	}

	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}

	return scheme + "://" + r.Host
}

// FeedURL is the address of the feed of a source, with the token when the source needs it.
func FeedURL(base string, src store.Source) string {
	u := base + "/feed/" + src.Slug
	if src.AuthRequired {
		u += "?token=" + url.QueryEscape(src.Token)
	}

	return u
}

func (h *Handler) view(r *http.Request, src store.Source) pages.SourceView {
	count, err := h.store.ItemCount(src.ID)
	if err != nil {
		h.logError(r, "error counting the items", err)
	}

	return pages.SourceView{
		Source:    src,
		ItemCount: count,
		FeedURL:   FeedURL(h.baseURL(r), src),
		Interval:  h.scheduler.Interval(src.Category).String(),
	}
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	sources, err := h.store.Sources()
	if err != nil {
		h.logError(r, "error finding the sources", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	var groups []pages.CategoryGroup

	for _, src := range sources {
		if len(groups) == 0 || groups[len(groups)-1].Category != src.Category {
			groups = append(groups, pages.CategoryGroup{Category: src.Category})
		}

		g := &groups[len(groups)-1]
		g.Sources = append(g.Sources, h.view(r, src))
	}

	reddit, err := h.settings.RedditStatus()
	if err != nil {
		h.logError(r, "error reading the reddit settings", err)
	}

	_ = pages.Home(pages.HomeData{
		Groups:          groups,
		AuthDefault:     h.cfg.FeedAuthDefault,
		RedditAvailable: reddit.Configured,
	}).Render(r.Context(), w)
}

func (h *Handler) sourcePage(w http.ResponseWriter, r *http.Request) {
	src, err := h.store.FindSource(chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)

		return
	}

	if err != nil {
		h.logError(r, "error finding the source", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	items, err := h.store.Items(src.ID, itemsPageSize, 0)
	if err != nil {
		h.logError(r, "error finding the items", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	_ = pages.SourcePage(pages.ItemsData{Source: h.view(r, src), Items: items}).Render(r.Context(), w)
}

func (h *Handler) addSource(w http.ResponseWriter, r *http.Request) {
	const title = "Could not add the source"

	if err := r.ParseForm(); err != nil {
		h.toast(w, r, components.ToastError, title, "Invalid request.")

		return
	}

	category := r.PostFormValue("category")
	f, ok := h.fetchers[category]

	if !ok {
		h.toast(w, r, components.ToastError, title, "Choose a category.")

		return
	}

	prepared, err := f.Prepare(r.Context(), r.PostFormValue("target"))
	if err != nil {
		if !errors.Is(err, fetcher.ErrInvalidTarget) && !errors.Is(err, fetcher.ErrNotAFeed) && !errors.Is(err, fetcher.ErrNotConfigured) {
			h.logError(r, "error preparing the source", err)
		}

		h.toast(w, r, components.ToastError, title, err.Error())

		return
	}

	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" {
		name = prepared.Name
	}

	if name == "" {
		name = prepared.Target
	}

	src, err := h.store.AddSource(store.NewSource{
		Name:         name,
		Category:     category,
		Target:       prepared.Target,
		ResolvedURL:  prepared.ResolvedURL,
		SiteURL:      prepared.SiteURL,
		IconURL:      prepared.IconURL,
		Description:  prepared.Description,
		AuthRequired: r.PostFormValue("auth_required") != "",
	})
	if err != nil {
		h.logError(r, "error adding the source", err)
		h.toast(w, r, components.ToastError, title, "Something went wrong, please try again.")

		return
	}

	h.logger.InfoContext(r.Context(), "source added", slog.String("source", src.Slug), slog.String("category", src.Category))

	// the first poll does not wait for the interval
	h.scheduler.RefreshNow(src)
	htmxRedirect(w, "/")
}

// source finds the source of the request, and answers the request when there is none.
func (h *Handler) source(w http.ResponseWriter, r *http.Request) (store.Source, bool) {
	src, err := h.store.FindSource(chi.URLParam(r, "id"))
	if err == nil {
		return src, true
	}

	if errors.Is(err, store.ErrNotFound) {
		h.toast(w, r, components.ToastError, "", "That source no longer exists.")
	} else {
		h.logError(r, "error finding the source", err)
		h.toast(w, r, components.ToastError, "", "Something went wrong, please try again.")
	}

	return store.Source{}, false
}

func (h *Handler) card(w http.ResponseWriter, r *http.Request, src store.Source, toast *components.ToastProps) {
	_ = pages.SourceCard(h.view(r, src)).Render(r.Context(), w)

	if toast != nil {
		_ = components.ToastOOB(*toast).Render(r.Context(), w)
	}
}

func (h *Handler) mutated(w http.ResponseWriter, r *http.Request, src store.Source, err error, message string) {
	if err != nil {
		h.logError(r, "error changing the source", err)
		h.toast(w, r, components.ToastError, "", "Something went wrong, please try again.")

		return
	}

	h.card(w, r, src, &components.ToastProps{Variant: components.ToastSuccess, Message: message})
}

func (h *Handler) setAuth(w http.ResponseWriter, r *http.Request) {
	src, ok := h.source(w, r)
	if !ok {
		return
	}

	required := r.PostFormValue("required") == "1"

	updated, err := h.store.SetAuthRequired(src.ID, required)

	message := "The feed is public now, anyone with the address can read it."
	if required {
		message = "The feed needs the token now."
	}

	h.mutated(w, r, updated, err, message)
}

func (h *Handler) rotateToken(w http.ResponseWriter, r *http.Request) {
	src, ok := h.source(w, r)
	if !ok {
		return
	}

	updated, err := h.store.RotateToken(src.ID)
	h.mutated(w, r, updated, err, "A new token was made, update the address in your reader.")
}

func (h *Handler) setActive(w http.ResponseWriter, r *http.Request) {
	src, ok := h.source(w, r)
	if !ok {
		return
	}

	active := r.URL.Query().Get("active") == "true"

	updated, err := h.store.SetActive(src.ID, active)

	message := "Paused, the feed is not served until it is resumed."
	if active {
		message = "Resumed."
	}

	h.mutated(w, r, updated, err, message)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	src, ok := h.source(w, r)
	if !ok {
		return
	}

	message := "Refreshing, reload in a moment to see the result."
	if !h.scheduler.RefreshNow(src) {
		message = "It is being refreshed already."
	}

	h.card(w, r, src, &components.ToastProps{Variant: components.ToastInfo, Message: message})
}

func (h *Handler) deleteSource(w http.ResponseWriter, r *http.Request) {
	src, ok := h.source(w, r)
	if !ok {
		return
	}

	if err := h.store.DeleteSource(src.ID); err != nil {
		h.logError(r, "error deleting the source", err)
		h.toast(w, r, components.ToastError, "", "Could not delete the source.")

		return
	}

	h.logger.InfoContext(r.Context(), "source deleted", slog.String("source", src.Slug))

	// the card is swapped for nothing
	_ = components.ToastOOB(components.ToastProps{Variant: components.ToastSuccess, Message: "Deleted " + src.Name + "."}).Render(r.Context(), w)
}

// ---- settings ----

func (h *Handler) settingsPage(w http.ResponseWriter, r *http.Request) {
	reddit, err := h.settings.RedditStatus()
	if err != nil {
		h.logError(r, "error reading the reddit settings", err)
	}

	open, err := h.settings.RegistrationOpen()
	if err != nil {
		h.logError(r, "error reading the registration setting", err)
	}

	_ = pages.Settings(pages.SettingsData{Reddit: reddit, RegistrationOpen: open}).Render(r.Context(), w)
}

func (h *Handler) setRegistration(w http.ResponseWriter, r *http.Request) {
	open := r.PostFormValue("open") == "1"

	if err := h.settings.SetRegistrationOpen(open); err != nil {
		h.logError(r, "error saving the registration setting", err)
		h.toast(w, r, components.ToastError, "", "Something went wrong, please try again.")

		return
	}

	h.logger.InfoContext(r.Context(), "registration changed", slog.Bool("open", open))

	message := "Registration is closed, nobody else can make an account."
	if open {
		message = "Registration is open, anyone who can reach this page can make an account."
	}

	h.toast(w, r, components.ToastSuccess, "", message)
	// the toast is all that is wanted
	w.Header().Set("HX-Reswap", "none")
}

func (h *Handler) redditSection(w http.ResponseWriter, r *http.Request, toast components.ToastProps) {
	status, err := h.settings.RedditStatus()
	if err != nil {
		h.logError(r, "error reading the reddit settings", err)
	}

	_ = pages.RedditSection(status).Render(r.Context(), w)
	_ = components.ToastOOB(toast).Render(r.Context(), w)
}

func (h *Handler) saveReddit(w http.ResponseWriter, r *http.Request) {
	const title = "Reddit"

	if err := r.ParseForm(); err != nil {
		h.toast(w, r, components.ToastError, title, "Invalid request.")

		return
	}

	err := h.settings.SaveReddit(r.PostFormValue("client_id"), r.PostFormValue("client_secret"), r.PostFormValue("user_agent"))
	if errors.Is(err, settings.ErrIncomplete) {
		h.toast(w, r, components.ToastError, title, err.Error())

		return
	}

	if err != nil {
		h.logError(r, "error saving the reddit credentials", err)
		h.toast(w, r, components.ToastError, title, "Something went wrong, please try again.")

		return
	}

	h.logger.InfoContext(r.Context(), "reddit credentials saved")

	// the credentials are tried at once, so a typo shows now and not as a failing source later
	if v, ok := h.fetchers[db.CategoryReddit].(fetcher.Verifier); ok {
		if err := v.Verify(r.Context()); err != nil {
			h.redditSection(w, r, components.ToastProps{Variant: components.ToastWarning, Title: "Saved, but they do not work", Message: err.Error(), Duration: 8 * time.Second})

			return
		}
	}

	h.redditSection(w, r, components.ToastProps{Variant: components.ToastSuccess, Title: title, Message: "Saved, reddit accepted the credentials."})
}

func (h *Handler) clearReddit(w http.ResponseWriter, r *http.Request) {
	if err := h.settings.ClearReddit(); err != nil {
		h.logError(r, "error removing the reddit credentials", err)
		h.toast(w, r, components.ToastError, "Reddit", "Something went wrong, please try again.")

		return
	}

	h.logger.InfoContext(r.Context(), "reddit credentials removed")
	h.redditSection(w, r, components.ToastProps{Variant: components.ToastSuccess, Title: "Reddit", Message: "The saved credentials were removed."})
}

func (h *Handler) exportData(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer

	if err := backup.Export(h.store, &buf, r.URL.Query().Get("items") == "1"); err != nil {
		h.logError(r, "error exporting the data", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="rss-cacher-`+time.Now().UTC().Format("2006-01-02")+`.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())

	h.logger.InfoContext(r.Context(), "data exported", slog.Int("bytes", buf.Len()))
}

func (h *Handler) importData(w http.ResponseWriter, r *http.Request) {
	const title = "Import failed"

	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)

	file, _, err := r.FormFile("file")
	if err != nil {
		h.toast(w, r, components.ToastError, title, "Choose a backup file, up to 128 MB.")

		return
	}

	defer func() { _ = file.Close() }()

	sum, err := backup.Import(h.store, file, h.cfg.MaxItemsPerSource)
	if err != nil {
		if !errors.Is(err, backup.ErrInvalid) {
			h.logError(r, "error importing the data", err)
		}

		h.toast(w, r, components.ToastError, title, err.Error())

		return
	}

	h.logger.InfoContext(r.Context(), "data imported",
		slog.Int("added", sum.Added), slog.Int("skipped", sum.Skipped), slog.Int("items", sum.Items))

	h.toast(w, r, components.ToastSuccess, "Import done",
		fmt.Sprintf("%d sources added, %d already followed, %d new items.", sum.Added, sum.Skipped, sum.Items))
}
