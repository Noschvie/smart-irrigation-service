// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package web serves the pages of the Smart Irrigation Viewer: server-side
// rendered with templ and HTMX after the Phylax Syslog Viewer (O-06).
//
// Plan step 2 (docs/WEB-GUI-IMPLEMENTIERUNGSPLAN.md, 4.2) provides the
// skeleton: routes in the root and below the base path, /healthz, the app
// shell with navigation, user menu, theme and language, embedded assets and
// localized error pages. Views are added in their respective plan steps.
package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/Noschvie/smart-irrigation-service/api"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

//go:embed static/*
var staticFiles embed.FS

// languageCookieAge keeps the language choice for a year.
const languageCookieAge = 365 * 24 * time.Hour

// Dependencies of the handler.
type Dependencies struct {
	// Auth identifies the user of a request.
	Auth auth.Authenticator
	// SignIn provides the OIDC login, callback and logout routes.
	SignIn auth.SignInHandlers
	// BasePath is the normalised IRRIGATION_BASE_PATH ("/irrigation", or "").
	BasePath string
	// BackendURL is the internal REST base URL of the Go backend.
	BackendURL string
	// BackendWSURL is the internal WebSocket URL of the Go backend.
	BackendWSURL string
	// CookieSecure marks the viewer's cookies Secure (HTTPS only).
	CookieSecure bool
	Version      string
	Logger       *slog.Logger
	// Now returns the current time; tests set a fixed clock.
	Now func() time.Time
	// Location is the time zone of server-rendered times, the same as that
	// of the backend; time.Local (TZ) when nil.
	Location *time.Location
}

type handler struct {
	Dependencies
	// assetVersion is appended to the URLs of static files (assetURL).
	assetVersion string
	// apiProxy forwards only requests admitted by the GUI-Core allowlist.
	apiProxy http.Handler
	// weather is the running request for the complete weather, shared by
	// all pages and fragments.
	weather flight[weatherData]
}

// NewHandler returns the HTTP handler with all routes and security headers.
func NewHandler(deps Dependencies) http.Handler {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Location == nil {
		deps.Location = time.Local
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Auth == nil {
		deps.Auth = auth.Pending{}
	}
	h := &handler{
		Dependencies: deps,
		assetVersion: assetVersion(deps.Version, deps.Now()),
		apiProxy:     newRESTProxy(deps.BackendURL, deps.Logger),
	}
	h.weather.timeout = weatherFetchTimeout
	h.weather.fetch = h.fetchWeather

	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}

	// Every view requires an identity with a GUI role; static files, the
	// health check and the language switch do not.
	views := http.NewServeMux()
	for _, p := range pages {
		pattern := "GET " + p.Path
		if p.Path == "/" {
			pattern = "GET /{$}"
		}
		views.HandleFunc(pattern, h.view(p))
	}
	views.HandleFunc("/", h.notFound)

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("POST /language", h.language)
	mux.Handle("/api", h.apiAccess(h.apiProxy))
	mux.Handle("/api/", h.apiAccess(h.apiProxy))
	mux.Handle("GET /docs/swagger-ui.html", h.requireAccess(h.adminDocs(http.HandlerFunc(h.swaggerDocs))))
	mux.Handle("GET /docs/openapi.yaml", h.requireAccess(h.adminDocs(http.HandlerFunc(h.openAPIDocument))))
	mux.Handle("GET /dashboard/weather-config", h.jsonAccess(h.dashboardWeatherConfig))
	mux.Handle("GET /fragments/dashboard/zones", h.jsonAccess(h.zonesFragment))
	mux.Handle("GET /fragments/dashboard/weather", h.jsonAccess(h.weatherFragment))
	mux.Handle("GET /fragments/dashboard/rain", h.jsonAccess(h.rainFragment))
	mux.Handle("GET /fragments/runs", h.jsonAccess(h.runsFragment))
	mux.HandleFunc("GET /ws", h.websocketProxy)
	if h.SignIn != nil {
		mux.HandleFunc("GET /auth/login", noStore(h.SignIn.Login))
		mux.HandleFunc("GET /auth/callback", noStore(h.SignIn.Callback))
		mux.HandleFunc("GET /auth/error", h.signInFailure)
		mux.HandleFunc("POST /auth/logout", noStore(h.SignIn.Logout))
	}
	mux.Handle("/", h.requireAccess(views))

	root := mount(h.BasePath, mux, http.HandlerFunc(h.healthz))
	formActionOrigin := ""
	if h.SignIn != nil {
		formActionOrigin = h.SignIn.FormActionOrigin()
	}
	return securityHeaders(withBasePath(h.BasePath, withLanguage(root)), formActionOrigin)
}

type identityKey struct{}

func identityFrom(ctx context.Context) *auth.Identity {
	id, _ := ctx.Value(identityKey{}).(*auth.Identity)
	return id
}

// requireAccess lets only users with a GUI role through (11.10). Anonymous
// requests are sent through the configured OIDC sign-in.
func (h *handler) requireAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := h.Auth.Identify(r)
		switch {
		case errors.Is(err, auth.ErrNotSignedIn) && h.SignIn != nil:
			w.Header().Set("Cache-Control", "no-store")
			target := r.URL.RequestURI()
			if !localPath(r.URL.Path) {
				target = "/"
			}
			loginURL := h.BasePath + "/auth/login?return=" + url.QueryEscape(target)
			if r.Header.Get("HX-Request") == "true" {
				// A boosted htmx request follows a 302 with fetch, which
				// cannot reach Keycloak cross-origin. HX-Redirect makes htmx
				// load the sign-in as a full page instead.
				w.Header().Set("HX-Redirect", loginURL)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, loginURL, http.StatusFound)
			return
		case errors.Is(err, auth.ErrSignInUnavailable), errors.Is(err, auth.ErrNotSignedIn):
			h.renderError(w, r, http.StatusServiceUnavailable, "error.signin", nil)
			return
		case err != nil:
			h.Logger.Error("identifying the user failed", "path", r.URL.Path, "error", err)
			h.renderError(w, r, http.StatusServiceUnavailable, "error.signin", nil)
			return
		case id == nil || !id.HasAccess():
			h.renderError(w, r, http.StatusForbidden, "error.norole", id)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
	})
}

// view renders a page; admin pages answer irrigation-users with 403
// without showing anything of the page (11.10).
func (h *handler) view(p Page) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := identityFrom(r.Context())
		if p.AdminOnly && !id.IsAdmin() {
			h.renderError(w, r, http.StatusForbidden, "error.forbidden", id)
			return
		}
		if p.Key == "wallpanel" {
			h.render(w, r, http.StatusOK, WallPanel(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id)))
			return
		}
		switch p.Key {
		case "dashboard":
			h.render(w, r, http.StatusOK, DashboardPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), h.loadDashboard(r.Context(), id)))
			return
		case "rain":
			h.render(w, r, http.StatusOK, RainForecastPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), h.loadRain(r.Context(), pageWait)))
			return
		case "runs":
			view, _ := h.loadRuns(r.Context(), parseRunsFilter(r.URL.Query()), pageWait)
			h.render(w, r, http.StatusOK, RunsPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), view))
			return
		case "sequences", "schedules":
			h.render(w, r, http.StatusOK, PlanningPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), p.Key, h.initialData(r.Context(), p.Key)))
			return
		case "setup":
			h.render(w, r, http.StatusOK, SetupPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), h.initialData(r.Context(), p.Key)))
			return
		case "services":
			h.render(w, r, http.StatusOK, ServicesPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), h.initialData(r.Context(), p.Key)))
			return
		case "logs":
			h.render(w, r, http.StatusOK, LogsPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id)))
			return
		case "help":
			h.render(w, r, http.StatusOK, HelpPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id)))
			return
		case "apidocs":
			h.render(w, r, http.StatusOK, APIDocsPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id)))
			return
		}
		h.render(w, r, http.StatusOK, PlaceholderPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, id), p))
	}
}

func (h *handler) adminDocs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := identityFrom(r.Context())
		if id == nil || !id.IsAdmin() {
			h.renderError(w, r, http.StatusForbidden, "error.forbidden", id)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) swaggerDocs(w http.ResponseWriter, r *http.Request) {
	p := Page{Key: "apidocs", Path: "/api-docs", Group: "help", AdminOnly: true, Step: 8}
	h.render(w, r, http.StatusOK, APIDocsPage(h.meta(r, i18n.Text(r.Context(), p.TitleKey()), &p, identityFrom(r.Context()))))
}

func (h *handler) openAPIDocument(w http.ResponseWriter, r *http.Request) {
	document, err := api.Specification.ReadFile("openapi.yaml")
	if err != nil {
		h.Logger.Error("reading OpenAPI document failed", "error", err)
		http.Error(w, "API documentation unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(document); err != nil {
		h.Logger.Error("writing OpenAPI document failed", "error", err)
	}
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.renderError(w, r, http.StatusNotFound, "error.notfound", identityFrom(r.Context()))
}

// meta collects what the shell needs. Without an identity there is no
// navigation and no user name.
func (h *handler) meta(r *http.Request, title string, current *Page, id *auth.Identity) PageMeta {
	meta := PageMeta{
		Title:        title,
		Current:      current,
		Identity:     id,
		Lang:         i18n.From(r.Context()),
		Version:      h.Version,
		AssetVersion: h.assetVersion,
		ReturnPath:   r.URL.Path,
	}
	if r.URL.RawQuery != "" {
		meta.ReturnPath += "?" + r.URL.RawQuery
	}
	if id.HasAccess() {
		meta.Groups = navigation(id)
	}
	return meta
}

// renderError renders a localized error page; key names the texts
// "<key>.title" and "<key>.text".
func (h *handler) renderError(w http.ResponseWriter, r *http.Request, status int, key string, id *auth.Identity) {
	title := i18n.Text(r.Context(), key+".title")
	h.render(w, r, status, ErrorPage(h.meta(r, title, nil, id), title, i18n.Text(r.Context(), key+".text")))
}

func (h *handler) signInFailure(w http.ResponseWriter, r *http.Request) {
	title := i18n.Text(r.Context(), "error.signin.title")
	h.render(w, r, http.StatusUnauthorized, SignInErrorPage(
		h.meta(r, title, nil, nil), title, i18n.Text(r.Context(), "error.signin.text"),
		i18n.Text(r.Context(), "error.signin.retry"),
	))
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := component.Render(r.Context(), w); err != nil {
		h.Logger.Error("render failed", "path", r.URL.Path, "error", err)
	}
}

// healthz answers without sign-in and without irrigation data, in the root
// and below the base path (11.9).
func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": h.Version})
}

// language stores the language chosen in the user menu in a cookie and
// returns to the page (O-08). It works without JavaScript and without
// sign-in, so the notice pages can be switched as well.
func (h *handler) language(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	lang, ok := i18n.Parse(r.PostForm.Get("lang"))
	if !ok {
		http.Error(w, "unknown language", http.StatusBadRequest)
		return
	}
	if id, err := h.Auth.Identify(r); err == nil {
		if id == nil || id.CSRFToken == "" ||
			subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf_token")), []byte(id.CSRFToken)) != 1 {
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
			return
		}
	} else if !errors.Is(err, auth.ErrNotSignedIn) && !errors.Is(err, auth.ErrSignInUnavailable) {
		h.Logger.Error("identifying user for language change failed", "path", r.URL.Path, "error", err)
		http.Error(w, "sign-in unavailable", http.StatusServiceUnavailable)
		return
	}
	cookiePath := h.BasePath + "/"
	http.SetCookie(w, &http.Cookie{
		Name:     i18n.CookieName,
		Value:    string(lang),
		Path:     cookiePath,
		MaxAge:   int(languageCookieAge.Seconds()),
		HttpOnly: true,
		Secure:   h.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	target := r.PostForm.Get("return")
	if !localPath(target) {
		target = "/"
	}
	http.Redirect(w, r, h.BasePath+target, http.StatusSeeOther)
}

// withLanguage puts the language of the request into the context.
func withLanguage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := i18n.Negotiate(r)
		w.Header().Set("Content-Language", string(lang))
		w.Header().Add("Vary", "Accept-Language, Cookie")
		next.ServeHTTP(w, r.WithContext(i18n.WithLang(r.Context(), lang)))
	})
}

// securityHeaders sets a strict Content Security Policy (no inline scripts
// or styles; htmx indicator styles are disabled in the htmx-config meta tag)
// and the usual hardening headers.
func securityHeaders(next http.Handler, formActionOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		formAction := "'self'"
		if formActionOrigin != "" {
			formAction += " " + formActionOrigin
		}
		header.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action "+formAction)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// cacheStatic lets browsers cache static files: versioned URLs (assetURL)
// for a year, others, e.g. the fonts referenced by app.css, for an hour.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		next.ServeHTTP(w, r)
	})
}

func noStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}
