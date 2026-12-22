package db

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPublicDashboardQueries(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := store.PublicOverview(ctx); err != nil {
		t.Fatalf("PublicOverview: %v", err)
	}
	if _, err := store.PublicTimeseries(ctx, time.Now().Add(-24*time.Hour), "1 hour"); err != nil {
		t.Fatalf("PublicTimeseries: %v", err)
	}
	if _, err := store.PublicVerdicts(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicVerdicts: %v", err)
	}
	if _, err := store.PublicProviders(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicProviders: %v", err)
	}
	if _, err := store.PublicProviderComparison(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicProviderComparison: %v", err)
	}
}
