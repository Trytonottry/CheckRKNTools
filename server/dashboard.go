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
	PublicDashboardAnalytics(context.Context, time.Time, time.Time, string, string) (db.PublicDashboardAnalytics, error)
	PublicDashboardVerdictsFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardVerdict, error)
	PublicDashboardProvidersFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardProvider, error)
	PublicDashboardComparisonFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardComparison, error)
	PublicDashboardHeatmap(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardHeatmapCell, error)
	PublicDashboardProviderAnomalies(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardProviderAnomalies, error)
	PublicDashboardMethodologyQuality(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardMethodologyQuality, error)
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
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics", app.handlePublicAnalytics)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/verdicts", app.handlePublicAnalyticsVerdicts)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/providers", app.handlePublicAnalyticsProviders)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/comparison", app.handlePublicAnalyticsComparison)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/heatmap", app.handlePublicAnalyticsHeatmap)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/provider-anomalies", app.handlePublicAnalyticsProviderAnomalies)
	mux.HandleFunc("GET /api/v1/public/dashboard/analytics/methodology-quality", app.handlePublicAnalyticsMethodologyQuality)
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

type dashboardFilters struct {
	From     time.Time
	To       time.Time
	Bucket   string
	Provider string
}

func parseDashboardFilters(r *http.Request) (dashboardFilters, error) {
	q := r.URL.Query()
	fromText, toText := strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to"))
	if fromText == "" || toText == "" {
		return dashboardFilters{}, errors.New("from and to are required (YYYY-MM-DD or RFC3339)")
	}
	parseBound := func(value string, isEnd bool) (time.Time, error) {
		if parsed, parseErr := time.Parse(time.RFC3339, value); parseErr == nil {
			if isEnd {
				parsed = parsed.Add(time.Microsecond)
			}
			return parsed.UTC(), nil
		}
		parsed, parseErr := time.Parse("2006-01-02", value)
		if parseErr != nil {
			return time.Time{}, parseErr
		}
		if isEnd {
			parsed = parsed.AddDate(0, 0, 1)
		}
		return parsed.UTC(), nil
	}
	from, err := parseBound(fromText, false)
	if err != nil {
		return dashboardFilters{}, errors.New("from must be YYYY-MM-DD or RFC3339 timestamp")
	}
	to, err := parseBound(toText, true)
	if err != nil {
		return dashboardFilters{}, errors.New("to must be YYYY-MM-DD or RFC3339 timestamp")
	}
	if !to.After(from) {
		return dashboardFilters{}, errors.New("to must not be earlier than from")
	}
	if to.Sub(from) > 366*24*time.Hour {
		return dashboardFilters{}, errors.New("date range must not exceed 366 days")
	}
	if to.After(time.Now().UTC().Add(24 * time.Hour)) {
		return dashboardFilters{}, errors.New("date range must not include future dates")
	}
	bucket := strings.TrimSpace(q.Get("bucket"))
	switch bucket {
	case "", "15 minutes":
		bucket = "15 minutes"
	case "1 hour", "6 hours", "1 day":
	default:
		return dashboardFilters{}, errors.New("bucket must be one of: 15 minutes, 1 hour, 6 hours, 1 day")
	}
	duration := to.Sub(from)
	maxBuckets := time.Duration(1998)
	bucketDuration := map[string]time.Duration{
		"15 minutes": 15 * time.Minute,
		"1 hour":     time.Hour,
		"6 hours":    6 * time.Hour,
		"1 day":      24 * time.Hour,
	}[bucket]
	if duration > maxBuckets*bucketDuration {
		return dashboardFilters{}, errors.New("selected aggregation interval would exceed 2000 data points")
	}
	provider := strings.TrimSpace(q.Get("provider"))
	if len(provider) > 128 {
		return dashboardFilters{}, errors.New("provider filter is too long")
	}
	return dashboardFilters{From: from, To: to, Bucket: bucket, Provider: provider}, nil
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

func (a *api) dashboardFilterRequest(w http.ResponseWriter, r *http.Request) (publicDashboardStore, dashboardFilters, bool) {
	store, ok := a.publicStore(w)
	if !ok {
		return nil, dashboardFilters{}, false
	}
	filters, err := parseDashboardFilters(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_filters", err.Error())
		return nil, dashboardFilters{}, false
	}
	return store, filters, true
}

func (a *api) handlePublicAnalytics(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardAnalytics(ctx, f.From, f.To, f.Bucket, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) handlePublicAnalyticsVerdicts(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardVerdictsFiltered(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicAnalyticsProviders(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardProvidersFiltered(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicAnalyticsComparison(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardComparisonFiltered(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicAnalyticsHeatmap(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardHeatmap(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicAnalyticsProviderAnomalies(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardProviderAnomalies(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (a *api) handlePublicAnalyticsMethodologyQuality(w http.ResponseWriter, r *http.Request) {
	store, f, ok := a.dashboardFilterRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	result, err := store.PublicDashboardMethodologyQuality(ctx, f.From, f.To, f.Provider)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "dashboard_query_failed", "dashboard data is temporarily unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": result})
}
