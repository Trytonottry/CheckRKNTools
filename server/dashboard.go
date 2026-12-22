package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"ip_checker/pkg/db"
)

//go:embed web/*
var dashboardFiles embed.FS

type publicDashboardStore interface {
	PublicOverview(context.Context) (db.PublicDashboardOverview, error)
	PublicTimeseries(context.Context, time.Time, string) ([]db.PublicDashboardBucket, error)
	PublicVerdicts(context.Context, time.Time) ([]db.PublicDashboardVerdict, error)
	PublicProviders(context.Context, time.Time) ([]db.PublicDashboardProvider, error)
	PublicProviderComparison(context.Context, time.Time) ([]db.PublicDashboardComparison, error)
}

func registerPublicDashboard(mux *http.ServeMux, app *api) {
	web, err := fs.Sub(dashboardFiles, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	mux.HandleFunc("GET /api/v1/public/dashboard/overview", app.handlePublicOverview)
	mux.HandleFunc("GET /api/v1/public/dashboard/timeseries", app.handlePublicTimeseries)
	mux.HandleFunc("GET /api/v1/public/dashboard/verdicts", app.handlePublicVerdicts)
	mux.HandleFunc("GET /api/v1/public/dashboard/providers", app.handlePublicProviders)
	mux.HandleFunc("GET /api/v1/public/dashboard/comparison", app.handlePublicProviderComparison)
}

func (a *api) publicStore(w http.ResponseWriter) (publicDashboardStore, bool) {
	store, ok := a.store.(publicDashboardStore)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "dashboard_unavailable", "public dashboard is unavailable")
		return nil, false
	}
	w.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=60")
	return store, true
}

func dashboardRange(r *http.Request) (time.Duration, string, error) {
	switch strings.TrimSpace(r.URL.Query().Get("range")) {
	case "", "24h":
		return 24 * time.Hour, "1 hour", nil
	case "7d":
		return 7 * 24 * time.Hour, "6 hours", nil
	case "30d":
		return 30 * 24 * time.Hour, "1 day", nil
	default:
		return 0, "", errors.New("range must be one of: 24h, 7d, 30d")
	}
}

func (a *api) handlePublicOverview(w http.ResponseWriter, r *http.Request) {
	store, ok := a.publicStore(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := store.PublicOverview(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) handlePublicTimeseries(w http.ResponseWriter, r *http.Request) {
	store, ok := a.publicStore(w)
	if !ok {
		return
	}
	duration, bucket, err := dashboardRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_range", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := store.PublicTimeseries(ctx, time.Now().UTC().Add(-duration), bucket)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"range": r.URL.Query().Get("range"), "items": result})
}

func (a *api) handlePublicVerdicts(w http.ResponseWriter, r *http.Request) {
	store, ok := a.publicStore(w)
	if !ok {
		return
	}
	duration, _, err := dashboardRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_range", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := store.PublicVerdicts(ctx, time.Now().UTC().Add(-duration))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicProviders(w http.ResponseWriter, r *http.Request) {
	store, ok := a.publicStore(w)
	if !ok {
		return
	}
	duration, _, err := dashboardRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_range", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := store.PublicProviders(ctx, time.Now().UTC().Add(-duration))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}


func (a *api) handlePublicProviderComparison(w http.ResponseWriter, r *http.Request) {
	store, ok := a.publicStore(w)
	if !ok {
		return
	}
	duration, _, err := dashboardRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_range", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := store.PublicProviderComparison(ctx, time.Now().UTC().Add(-duration))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}
