// Package server holds the routes of mklv.tech: the home page, the legal
// pages and the warming of the other services.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/dmikalova/login/client"
	"github.com/dmikalova/mklv-ui/httpx"
	"github.com/dmikalova/mklv-ui/layout"
	"github.com/dmikalova/mklv-ui/legal"
	"github.com/dmikalova/mklv-ui/ratelimit"
	"github.com/dmikalova/mklv-ui/robots"
	"github.com/dmikalova/project-standards/web/compress"

	"github.com/dmikalova/mklv.tech/internal/warm"
	"github.com/dmikalova/mklv.tech/internal/web"
)

// warmPath is the path that Cloud Scheduler posts to. The infrastructure
// repository has it too.
const warmPath = "/api/warm"

// The cache rules of the pages. The home page depends on the session.
const (
	cachePrivate = "private, no-store"
	cachePublic  = "public, max-age=3600"
)

// Warmer warms the other services.
type Warmer interface {
	Warm(ctx context.Context) ([]warm.Result, error)
}

// Options are the parts of the server.
type Options struct {
	Warmer Warmer
	// LoginKeys gives the public keys of the login service. Nil fetches them
	// from it. Only a test sets them.
	LoginKeys client.KeySource
	Logger    *slog.Logger
}

type server struct {
	warmer Warmer
	login  *client.Client
	log    *slog.Logger
}

// New returns the handler of every route.
func New(o Options) http.Handler {
	s := &server{
		warmer: o.Warmer,
		login:  client.New(client.Config{Domain: web.Domain, Keys: o.LoginKeys}),
		log:    o.Logger,
	}
	home := s.login.Middleware(http.HandlerFunc(s.home))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST "+warmPath, s.warm)
	mux.Handle("GET /robots.txt", robots.Handler())
	mux.Handle("GET /static/", web.Site.Files.Handler())
	mux.Handle("GET /favicon.svg", web.Site.Files.File(web.Site.Theme.DefaultFavicon()))
	mux.HandleFunc("GET "+legal.PrivacyPath, s.page(web.Privacy(), cachePublic))
	mux.HandleFunc("GET "+legal.TermsPath, s.page(web.Terms(), cachePublic))
	mux.Handle("GET /{$}", home)
	mux.Handle("GET /", layout.NotFoundView(home))

	h := httpx.Headers(
		httpx.TrimSlash(mux),
		httpx.WithFunc("X-Robots-Tag", func(r *http.Request) string {
			return robots.Tag(r, robots.DefaultNoIndex...)
		}),
		httpx.With("Content-Security-Policy", web.CSP),
	)

	// A limit on the warming would stop it for all the services.
	return ratelimit.Wrap(compress.Wrap(h, compress.Default), warmPath)
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "OK")
}

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	v := web.NewHomeView(client.UserFrom(r.Context()), s.login.SignInURL(web.Origin+"/"))
	s.page(web.Home(v), cachePrivate)(w, r)
}

func (s *server) page(c templ.Component, cache string) http.HandlerFunc {
	h := templ.Handler(c, templ.WithErrorHandler(
		func(r *http.Request, err error) http.Handler {
			s.log.Error("render the page", "path", r.URL.Path, "error", err)

			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "The page has a problem.", http.StatusInternalServerError)
			})
		}))

	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", cache)
		h.ServeHTTP(w, r)
	}
}

type summary struct {
	Timestamp string        `json:"timestamp"`
	Total     int           `json:"total"`
	Success   int           `json:"success"`
	Failed    int           `json:"failed"`
	Services  []warm.Result `json:"services"`
}

// warm answers 200 also if a service fails: the summary tells which one. The
// run does not stop if the caller leaves.
func (s *server) warm(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithoutCancel(r.Context())

	results, err := s.warmer.Warm(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "warming failed", "error", err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, http.StatusText(http.StatusInternalServerError))

		return
	}

	sum := summary{
		Timestamp: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		Total:     len(results),
		Services:  results,
	}

	for _, res := range results {
		if res.Status == warm.OK {
			sum.Success++
		} else {
			sum.Failed++
		}
	}

	s.log.InfoContext(ctx, "Warming complete", "summary", sum)

	var body bytes.Buffer

	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(sum); err != nil {
		s.log.ErrorContext(ctx, "encode the summary", "error", err)
		http.Error(w, "the summary has a problem", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(bytes.TrimSuffix(body.Bytes(), []byte("\n")))
}
