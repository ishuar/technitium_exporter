package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/promslog"
	"github.com/prometheus/exporter-toolkit/bootstrap"
)

const endToEndToken = "end-to-end-token"

// fakeTechnitium is a minimal Technitium web service. Its last-hour chart
// has one entry per element of totals; a test appends to totals to let time
// pass.
type fakeTechnitium struct {
	t      *testing.T
	totals []float64

	// updateChecks counts the update check requests.
	updateChecks int
	// updateCheckFails makes the update check answer as Technitium does when
	// it cannot reach its update server.
	updateCheckFails bool
}

func (f *fakeTechnitium) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+endToEndToken {
		_, _ = w.Write([]byte(`{"status":"invalid-token"}`))
		return
	}
	switch r.URL.Path {
	case "/api/dashboard/stats/get":
	case "/api/user/session/get":
		// The session details repeat the token, as Technitium does.
		_, _ = fmt.Fprintf(w, `{"username":"exporter","token":%q,"info":{"version":"15.6.2","uptimestamp":"2026-12-10T01:11:37.5042141Z"},"status":"ok"}`, endToEndToken)
		return
	case "/api/user/checkForUpdate":
		f.updateChecks++
		if f.updateCheckFails {
			_, _ = w.Write([]byte(`{"response":{"dnsServerEnableCheckForUpdate":true,"updateAvailable":false},"status":"ok"}`))
			return
		}
		_, _ = w.Write([]byte(`{"response":{"dnsServerEnableCheckForUpdate":true,"updateAvailable":true,` +
			`"updateVersion":"15.7","currentVersion":"15.6.2"},"status":"ok"}`))
		return
	default:
		f.t.Errorf("unexpected request to %s", r.URL.Path)
		http.NotFound(w, r)
		return
	}

	start := time.Date(2026, 12, 7, 10, 1, 0, 0, time.UTC)
	labels := make([]string, len(f.totals))
	zeros := make([]float64, len(f.totals))
	for i := range f.totals {
		labels[i] = start.Add(time.Duration(i) * time.Minute).Format("2006-01-02T15:04:05.0000000Z")
	}
	dataset := func(label string, data []float64) map[string]any {
		return map[string]any{"label": label, "data": data}
	}
	response := map[string]any{
		"status": "ok",
		"response": map[string]any{
			"stats": map[string]any{"zones": 19, "cachedEntries": 6330, "totalClients": 6},
			"mainChartData": map[string]any{
				"labels": labels,
				"datasets": []any{
					dataset("Total", f.totals),
					dataset("No Error", f.totals),
					dataset("Server Failure", zeros),
					dataset("NX Domain", zeros),
					dataset("Refused", zeros),
					dataset("Authoritative", zeros),
					dataset("Recursive", f.totals),
					dataset("Cached", zeros),
					dataset("Blocked", zeros),
					dataset("Dropped", zeros),
				},
			},
		},
	}
	if err := json.NewEncoder(w).Encode(response); err != nil {
		f.t.Errorf("encoding the response: %v", err)
	}
}

// scrapeBody requests the metrics page once and returns its text.
func scrapeBody(t *testing.T, handler http.Handler) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("scrape returned HTTP %d: %s", recorder.Code, recorder.Body)
	}
	return recorder.Body.String()
}

func wantLine(t *testing.T, body, line string) {
	t.Helper()
	if !slices.Contains(strings.Split(body, "\n"), line) {
		t.Errorf("metrics page has no line %q", line)
	}
}

// The whole path: flags, token, HTTP client, collector and metrics page.
func TestEndToEnd(t *testing.T) {
	technitium := &fakeTechnitium{t: t, totals: []float64{5, 7, 0}}
	server := httptest.NewServer(technitium)
	defer server.Close()

	t.Setenv(tokenEnv, endToEndToken)
	cfg := parse(t, "--technitium.url="+server.URL)
	b := &bootstrap.Bootstrap{Registry: prometheus.NewRegistry(), Logger: promslog.NewNopLogger()}

	handler, err := newMetricsHandler(b, cfg)
	if err != nil {
		t.Fatalf("newMetricsHandler: %v", err)
	}

	body := scrapeBody(t, handler)
	wantLine(t, body, "technitium_up 1")
	wantLine(t, body, "technitium_zones 19")
	wantLine(t, body, "technitium_queries_total 0")
	wantLine(t, body, `technitium_dns_server_info{version="15.6.2"} 1`)
	wantLine(t, body, "technitium_dns_server_start_time_seconds 1.796865097e+09")
	if !strings.Contains(body, "technitium_exporter_build_info{") {
		t.Error("metrics page has no technitium_exporter_build_info")
	}
	if strings.Contains(body, "update") || technitium.updateChecks != 0 {
		t.Errorf("update metrics or update checks (%d) although the update check is off", technitium.updateChecks)
	}
	for _, private := range []string{"client_ip", "domain="} {
		if strings.Contains(body, private) {
			t.Errorf("metrics page contains %q although the optional collectors are off", private)
		}
	}
	if strings.Contains(body, endToEndToken) {
		t.Error("metrics page contains the API token")
	}

	// A minute later: the third entry is finalised with 11 queries and a
	// fourth, not yet finalised one has appeared.
	technitium.totals = []float64{5, 7, 11, 0}
	body = scrapeBody(t, handler)
	wantLine(t, body, "technitium_queries_total 11")
	wantLine(t, body, `technitium_responses_total{rcode="NOERROR"} 11`)
	wantLine(t, body, fmt.Sprintf(`technitium_last_counted_minute_timestamp_seconds{scope="server"} %g`,
		float64(time.Date(2026, 12, 7, 10, 3, 0, 0, time.UTC).Unix())))
}

// The update check against an HTTP server: scrapes inside the interval share
// one request to Technitium.
func TestEndToEndUpdateCheckIsRequestedOncePerInterval(t *testing.T) {
	technitium := &fakeTechnitium{t: t, totals: []float64{5, 7, 0}}
	server := httptest.NewServer(technitium)
	defer server.Close()

	t.Setenv(tokenEnv, endToEndToken)
	cfg := parse(t, "--technitium.url="+server.URL, "--collector.update-check")
	b := &bootstrap.Bootstrap{Registry: prometheus.NewRegistry(), Logger: promslog.NewNopLogger()}
	handler, err := newMetricsHandler(b, cfg)
	if err != nil {
		t.Fatalf("newMetricsHandler: %v", err)
	}

	var body string
	for range 3 {
		body = scrapeBody(t, handler)
	}

	if technitium.updateChecks != 1 {
		t.Errorf("update check requests = %d after 3 scrapes, want 1", technitium.updateChecks)
	}
	wantLine(t, body, `technitium_dns_server_update_available{current_version="15.6.2",latest_version="15.7"} 1`)
	wantLine(t, body, "technitium_dns_server_update_check_success 1")
	if !strings.Contains(body, "\ntechnitium_dns_server_update_check_last_timestamp_seconds ") {
		t.Error("metrics page has no technitium_dns_server_update_check_last_timestamp_seconds")
	}
	if strings.Contains(body, endToEndToken) {
		t.Error("metrics page contains the API token")
	}
}

func TestEndToEndFailedUpdateCheckKeepsTheLastResult(t *testing.T) {
	technitium := &fakeTechnitium{t: t, totals: []float64{5, 7, 0}}
	server := httptest.NewServer(technitium)
	defer server.Close()

	t.Setenv(tokenEnv, endToEndToken)
	// The interval is so short that the second scrape of this test makes a
	// check again.
	const interval = time.Millisecond
	cfg := parse(t, "--technitium.url="+server.URL,
		"--collector.update-check", "--collector.update-check.interval="+interval.String())
	b := &bootstrap.Bootstrap{Registry: prometheus.NewRegistry(), Logger: promslog.NewNopLogger()}
	handler, err := newMetricsHandler(b, cfg)
	if err != nil {
		t.Fatalf("newMetricsHandler: %v", err)
	}
	const available = `technitium_dns_server_update_available{current_version="15.6.2",latest_version="15.7"} 1`

	body := scrapeBody(t, handler)
	wantLine(t, body, available)
	wantLine(t, body, "technitium_dns_server_update_check_success 1")

	technitium.updateCheckFails = true
	time.Sleep(5 * interval)
	body = scrapeBody(t, handler)

	if technitium.updateChecks != 2 {
		t.Fatalf("update check requests = %d, want 2", technitium.updateChecks)
	}
	// The scrape is complete, and the result of the first check is kept.
	wantLine(t, body, "technitium_up 1")
	wantLine(t, body, "technitium_zones 19")
	wantLine(t, body, "technitium_dns_server_update_check_success 0")
	wantLine(t, body, available)
}

func TestEndToEndWithARejectedToken(t *testing.T) {
	server := httptest.NewServer(&fakeTechnitium{t: t, totals: []float64{5, 0}})
	defer server.Close()

	t.Setenv(tokenEnv, "wrong-token")
	cfg := parse(t, "--technitium.url="+server.URL)
	b := &bootstrap.Bootstrap{Registry: prometheus.NewRegistry(), Logger: promslog.NewNopLogger()}

	// A bad token must not stop the exporter: it reports technitium_up 0.
	handler, err := newMetricsHandler(b, cfg)
	if err != nil {
		t.Fatalf("newMetricsHandler: %v", err)
	}
	body := scrapeBody(t, handler)
	wantLine(t, body, "technitium_up 0")
	if strings.Contains(body, "technitium_zones") {
		t.Error("metrics page has Technitium values although the token was rejected")
	}
}

func TestStartFailsWithoutAUsableConfiguration(t *testing.T) {
	tests := map[string]struct {
		token string
		args  []string
	}{
		"no token":        {"", nil},
		"bad URL":         {endToEndToken, []string{"--technitium.url=localhost:5380"}},
		"limit too large": {endToEndToken, []string{"--collector.clients.limit=5000"}},
		"no interval":     {endToEndToken, []string{"--collector.update-check.interval=0s"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv(tokenEnv, tt.token)
			cfg := parse(t, tt.args...)
			b := &bootstrap.Bootstrap{Registry: prometheus.NewRegistry(), Logger: promslog.NewNopLogger()}
			if _, err := newMetricsHandler(b, cfg); err == nil {
				t.Error("newMetricsHandler succeeded, want an error")
			}
		})
	}
}
