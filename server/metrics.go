package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"ip_checker/pkg/db"
)

type metricsSource interface {
	Metrics(context.Context) ([]db.Metric, error)
}

func metricsHandler(source metricsSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		metrics, err := source.Metrics(ctx)
		if err != nil {
			log.Printf("metrics: %v", err)
			http.Error(w, "metrics unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		for _, m := range metrics {
			fmt.Fprintf(w, "%s{%s=%q} %d\n", m.Name, m.Label, m.Value, m.Count)
		}
	}
}

// serveMetrics uses a separate listener so the public API proxy never exposes it.
func serveMetrics(ctx context.Context, address string, source metricsSource) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", metricsHandler(source))
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("metrics listener: %v", err)
	}
}
