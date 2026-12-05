package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/platform/config"
	migration "github.com/ramilS/faultline/internal/platform/migrate"
)

const (
	testMetricsAddress = "127.0.0.1:9090"
	testMetricsToken   = "0123456789abcdef"
)

func metricsConfig() config.Config {
	configuration := validConfig()
	configuration.Metrics = config.MetricsConfig{Address: testMetricsAddress, Token: testMetricsToken}
	return configuration
}

func serveRequest(handler http.Handler, method, target, authorization string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, http.NoBody)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRunServesMetricsOnlyOnTheMetricsListener(t *testing.T) {
	pool := &fakePool{}
	var publicMetricsBody string
	var unauthorized, scraped *httptest.ResponseRecorder
	dependencies := testDependencies(
		func() (config.Config, error) { return metricsConfig(), nil },
		func(context.Context, config.DatabaseConfig, func(error)) (*runtimeDatabase, error) {
			return &runtimeDatabase{Pool: pool, Users: unknownUsers{}}, nil
		},
		func(ctx context.Context, address string, handler http.Handler) error {
			if address == testMetricsAddress {
				<-ctx.Done()
				unauthorized = serveRequest(handler, http.MethodGet, "/metrics", "")
				scraped = serveRequest(handler, http.MethodGet, "/metrics", "Bearer "+testMetricsToken)
				return nil
			}
			serveRequest(handler, http.MethodPost, "/api/1/envelope/", "")
			publicMetricsBody = serveRequest(handler, http.MethodGet, "/metrics", "Bearer "+testMetricsToken).Body.String()
			return nil
		},
		func(string, migration.Action, io.Writer) error { return errors.New("unexpected migration") },
	)

	if code := run(t.Context(), nil, io.Discard, io.Discard, dependencies); code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if strings.Contains(publicMetricsBody, "faultline_ingest") {
		t.Fatal("the public listener served metrics")
	}
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("scrape without the token = %d, want 401", unauthorized.Code)
	}
	if scraped.Code != http.StatusOK {
		t.Fatalf("scrape with the token = %d, want 200", scraped.Code)
	}
	for _, line := range []string{
		`faultline_ingest_envelopes_rejected_total{reason="parse"} 1`,
		`faultline_notification_deliveries_total{outcome="sent"} 0`,
	} {
		if !strings.Contains(scraped.Body.String(), "\n"+line+"\n") {
			t.Fatalf("scrape lacks %q:\n%s", line, scraped.Body.String())
		}
	}
	if !strings.Contains(scraped.Body.String(), "\ngo_goroutines ") {
		t.Fatal("scrape lacks the Go runtime collector")
	}
}

func TestRunStopsWhenTheMetricsListenerFails(t *testing.T) {
	pool := &fakePool{}
	var stderr bytes.Buffer
	dependencies := testDependencies(
		func() (config.Config, error) { return metricsConfig(), nil },
		func(context.Context, config.DatabaseConfig, func(error)) (*runtimeDatabase, error) {
			return &runtimeDatabase{Pool: pool}, nil
		},
		func(ctx context.Context, address string, _ http.Handler) error {
			if address == testMetricsAddress {
				return errors.New("address already in use")
			}
			<-ctx.Done()
			return nil
		},
		func(string, migration.Action, io.Writer) error { return errors.New("unexpected migration") },
	)

	if code := run(t.Context(), nil, io.Discard, &stderr, dependencies); code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "faultline: metrics server: address already in use") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunStartsNoMetricsListenerByDefault(t *testing.T) {
	var addresses []string
	dependencies := testDependencies(
		func() (config.Config, error) { return validConfig(), nil },
		func(context.Context, config.DatabaseConfig, func(error)) (*runtimeDatabase, error) {
			return &runtimeDatabase{Pool: &fakePool{}}, nil
		},
		func(_ context.Context, address string, _ http.Handler) error {
			addresses = append(addresses, address)
			return nil
		},
		func(string, migration.Action, io.Writer) error { return errors.New("unexpected migration") },
	)

	if code := run(t.Context(), nil, io.Discard, io.Discard, dependencies); code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if len(addresses) != 1 || addresses[0] != ":8080" {
		t.Fatalf("listeners = %v, want only the public one", addresses)
	}
}
