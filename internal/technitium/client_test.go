package technitium

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testToken = "secret-token-1234"

// newTestClient starts a fake Technitium that answers every request with
// handler, and returns a client for it.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, testToken, "technitium_exporter/test")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client
}

// respond returns a handler that sends body with the given HTTP status.
func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestNewClientValidatesItsArguments(t *testing.T) {
	tests := []struct {
		name    string
		baseURL string
		token   string
		wantErr bool
	}{
		{"http URL", "http://localhost:5380", testToken, false},
		{"https URL with trailing slash", "https://dns.example.com/", testToken, false},
		{"no scheme", "localhost:5380", testToken, true},
		{"other scheme", "ftp://localhost", testToken, true},
		{"no host", "http://", testToken, true},
		{"credentials in URL", "http://admin:pw@localhost:5380", testToken, true},
		{"query string in URL", "http://localhost:5380/?token=abc", testToken, true},
		{"empty query in URL", "http://localhost:5380/?", testToken, true},
		{"fragment in URL", "http://localhost:5380/#dashboard", testToken, true},
		{"bare fragment in URL", "http://localhost:5380#", testToken, true},
		{"empty token", "http://localhost:5380", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewClient(tt.baseURL, tt.token, "")
			if (err != nil) != tt.wantErr {
				t.Errorf("NewClient(%q) error = %v, wantErr %v", tt.baseURL, err, tt.wantErr)
			}
		})
	}
}

func TestStatsSendsTheDocumentedRequest(t *testing.T) {
	fixture, err := os.ReadFile("testdata/stats_last_hour.json")
	if err != nil {
		t.Fatal(err)
	}

	var got *http.Request
	var gotForm url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		got, gotForm = r, r.PostForm
		_, _ = w.Write(fixture)
	})

	stats, err := client.Stats(context.Background())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if got.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", got.Method)
	}
	if got.URL.Path != "/api/dashboard/stats/get" {
		t.Errorf("path = %s", got.URL.Path)
	}
	if got.URL.RawQuery != "" {
		t.Errorf("URL has a query string %q; the token must never be in the URL", got.URL.RawQuery)
	}
	if auth := got.Header.Get("Authorization"); auth != "Bearer "+testToken {
		t.Errorf("Authorization header = %q", auth)
	}
	if ua := got.Header.Get("User-Agent"); ua != "technitium_exporter/test" {
		t.Errorf("User-Agent = %q", ua)
	}
	for key, want := range map[string]string{"token": testToken, "type": "LastHour", "utc": "true"} {
		if gotForm.Get(key) != want {
			t.Errorf("form field %s = %q, want %q", key, gotForm.Get(key), want)
		}
	}

	if stats.Summary.Zones == nil || *stats.Summary.Zones != 19 {
		t.Errorf("Zones = %v, want 19", stats.Summary.Zones)
	}
	if stats.Summary.BlockListZones == nil || *stats.Summary.BlockListZones != 307447 {
		t.Errorf("BlockListZones = %v, want 307447", stats.Summary.BlockListZones)
	}
	if stats.Summary.AllowListZones == nil || *stats.Summary.AllowListZones != 0 {
		t.Errorf("AllowListZones = %v, want a reported 0", stats.Summary.AllowListZones)
	}
	if len(stats.MainChart.Labels) != 4 {
		t.Fatalf("labels = %d, want 4", len(stats.MainChart.Labels))
	}
	if len(stats.MainChart.Datasets) != 11 {
		t.Fatalf("datasets = %d, want 11", len(stats.MainChart.Datasets))
	}
	if first := stats.MainChart.Datasets[0]; first.Label != "Total" || first.Data[1] != 12 {
		t.Errorf("first dataset = %+v", first)
	}
}

func TestStatsLeavesUnreportedFieldsNil(t *testing.T) {
	client := newTestClient(t, respond(http.StatusOK,
		`{"status":"ok","response":{"stats":{"zones":2},"mainChartData":{"labels":[],"datasets":[]}}}`))

	stats, err := client.Stats(context.Background())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Summary.Zones == nil || *stats.Summary.Zones != 2 {
		t.Errorf("Zones = %v, want 2", stats.Summary.Zones)
	}
	if stats.Summary.CachedEntries != nil {
		t.Errorf("CachedEntries = %v, want nil for a field Technitium did not send", *stats.Summary.CachedEntries)
	}
}

func TestStatsFailures(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		check  func(t *testing.T, err error)
	}{
		{"HTTP error", http.StatusBadGateway, "bad gateway", nil},
		{"not JSON", http.StatusOK, "<html>login</html>", nil},
		{"JSON array", http.StatusOK, `[]`, nil},
		{"no status", http.StatusOK, `{}`, nil},
		{"invalid token", http.StatusOK, `{"status":"invalid-token"}`, func(t *testing.T, err error) {
			t.Helper()
			if !errors.Is(err, ErrInvalidToken) {
				t.Errorf("error = %v, want ErrInvalidToken", err)
			}
		}},
		{"API error", http.StatusOK, `{"status":"error","errorMessage":"Access was denied."}`, func(t *testing.T, err error) {
			t.Helper()
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *APIError", err)
			}
			if apiErr.Status != "error" || apiErr.Message != "Access was denied." {
				t.Errorf("APIError = %+v", apiErr)
			}
		}},
		{"ok without response", http.StatusOK, `{"status":"ok"}`, nil},
		{"response is not an object", http.StatusOK, `{"status":"ok","response":[1,2]}`, nil},
		{"no stats", http.StatusOK, `{"status":"ok","response":{"mainChartData":{"labels":[],"datasets":[]}}}`, nil},
		{"no chart", http.StatusOK, `{"status":"ok","response":{"stats":{"zones":1}}}`, nil},
		{"non-numeric value", http.StatusOK, `{"status":"ok","response":{"stats":{"zones":"many"},"mainChartData":{}}}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, respond(tt.status, tt.body))
			stats, err := client.Stats(context.Background())
			if err == nil {
				t.Fatalf("Stats returned %+v, want an error", stats)
			}
			if tt.check != nil {
				tt.check(t, err)
			}
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var elsewhereCalled bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		elsewhereCalled = true
	}))
	defer elsewhere.Close()

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusFound)
	})

	_, err := client.Stats(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP status 302") {
		t.Errorf("error = %v, want one naming HTTP status 302", err)
	}
	if elsewhereCalled {
		t.Error("the client followed the redirect; the token must not be sent to another address")
	}
}

func TestErrorsNeverContainTheToken(t *testing.T) {
	// A server that is closed again: the request fails to connect.
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	unreachable, err := NewClient(server.URL, testToken, "")
	if err != nil {
		t.Fatal(err)
	}

	clients := map[string]*Client{
		"unreachable":   unreachable,
		"HTTP error":    newTestClient(t, respond(http.StatusInternalServerError, "token="+testToken)),
		"not JSON":      newTestClient(t, respond(http.StatusOK, "not json")),
		"invalid token": newTestClient(t, respond(http.StatusOK, `{"status":"invalid-token"}`)),
		"bad redirect": newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "%zz"+testToken)
			w.WriteHeader(http.StatusFound)
		}),
		"API error": newTestClient(t, respond(http.StatusOK, `{"status":"error","errorMessage":"bad token `+testToken+`"}`)),
	}
	// Go quotes a malformed Location header with %q, which escapes a double
	// quote in the token; the escaped form must not appear either.
	quotedToken := `tok"en\1234`
	quoting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "%zz"+quotedToken)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(quoting.Close)
	quotingClient, err := NewClient(quoting.URL, quotedToken, "")
	if err != nil {
		t.Fatal(err)
	}
	tokens := map[*Client]string{quotingClient: quotedToken}
	clients["bad redirect, token with quote"] = quotingClient

	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			_, err := client.Stats(context.Background())
			if err == nil {
				t.Fatal("want an error")
			}
			token := testToken
			if tok, ok := tokens[client]; ok {
				token = tok
			}
			for _, form := range tokenForms(token) {
				if strings.Contains(err.Error(), form) {
					t.Errorf("error contains the token as %q: %v", form, err)
				}
			}
		})
	}
}

// tokenForms returns the token as written and as %q quoting escapes it,
// once and twice.
func tokenForms(token string) []string {
	forms := []string{token}
	for range 2 {
		q := strconv.Quote(forms[len(forms)-1])
		forms = append(forms, q[1:len(q)-1])
	}
	return forms
}

func TestNewClientErrorsNeverContainTheURLCredentials(t *testing.T) {
	for _, baseURL := range []string{
		"admin:hunter2@localhost:5380",
		"ftp://admin:hunter2@localhost",
		"http://admin:hunter2@",
		"http://admin:hunter2@localhost:bad",
		"http://admin:hunter2@local\x7fhost",
	} {
		_, err := NewClient(baseURL, testToken, "")
		if err == nil {
			t.Errorf("NewClient(%q) succeeded, want an error", baseURL)
			continue
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("NewClient(%q) error contains the password: %v", baseURL, err)
		}
	}
}

func TestCallHonoursTheContextDeadline(t *testing.T) {
	release := make(chan struct{})
	client := newTestClient(t, func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	})
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.Stats(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestTopClients(t *testing.T) {
	var gotForm url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.PostForm
		if r.URL.Path != "/api/dashboard/stats/getTop" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"status":"ok","response":{"topClients":[
			{"name":"192.168.10.5","domain":"server1.local","hits":236,"rateLimited":true},
			{"name":"162.158.180.45","hits":9,"rateLimited":false}]}}`))
	})

	clients, err := client.TopClients(context.Background(), 25)
	if err != nil {
		t.Fatalf("TopClients: %v", err)
	}
	for key, want := range map[string]string{"type": "LastHour", "statsType": "TopClients", "limit": "25"} {
		if gotForm.Get(key) != want {
			t.Errorf("form field %s = %q, want %q", key, gotForm.Get(key), want)
		}
	}
	want := []TopClient{
		{Name: "192.168.10.5", Domain: "server1.local", Hits: 236, RateLimited: true},
		{Name: "162.158.180.45", Hits: 9},
	}
	if len(clients) != len(want) {
		t.Fatalf("clients = %+v", clients)
	}
	for i := range want {
		if clients[i] != want[i] {
			t.Errorf("clients[%d] = %+v, want %+v", i, clients[i], want[i])
		}
	}
}

func TestTopClientsForMinuteRequestsOneWholeMinute(t *testing.T) {
	var gotForm url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.PostForm
		_, _ = w.Write([]byte(`{"status":"ok","response":{"topClients":[]}}`))
	})

	// A local time zone must not change the UTC timestamp that is sent.
	minuteEnd := time.Date(2026, 12, 7, 11, 38, 0, 0, time.FixedZone("CET", 3600))
	clients, err := client.TopClientsForMinute(context.Background(), minuteEnd, 100)
	if err != nil {
		t.Fatalf("TopClientsForMinute: %v", err)
	}
	if clients == nil || len(clients) != 0 {
		t.Errorf("clients = %#v, want an empty list", clients)
	}
	want := map[string]string{
		"type":      "Custom",
		"start":     "2026-12-07T10:38:00Z",
		"end":       "2026-12-07T10:38:00Z",
		"statsType": "TopClients",
		"limit":     "100",
	}
	for key, value := range want {
		if gotForm.Get(key) != value {
			t.Errorf("form field %s = %q, want %q", key, gotForm.Get(key), value)
		}
	}
}

func TestTopDomainLists(t *testing.T) {
	var gotType string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotType = r.PostForm.Get("statsType")
		_, _ = w.Write([]byte(`{"status":"ok","response":{
			"topDomains":[{"name":"example.org","hits":7}],
			"topBlockedDomains":[{"name":"ads.example","hits":3}]}}`))
	})

	domains, err := client.TopDomains(context.Background(), 10)
	if err != nil {
		t.Fatalf("TopDomains: %v", err)
	}
	if gotType != "TopDomains" {
		t.Errorf("statsType = %q", gotType)
	}
	if len(domains) != 1 || domains[0] != (TopDomain{Name: "example.org", Hits: 7}) {
		t.Errorf("domains = %+v", domains)
	}

	blocked, err := client.TopBlockedDomains(context.Background(), 10)
	if err != nil {
		t.Fatalf("TopBlockedDomains: %v", err)
	}
	if gotType != "TopBlockedDomains" {
		t.Errorf("statsType = %q", gotType)
	}
	if len(blocked) != 1 || blocked[0] != (TopDomain{Name: "ads.example", Hits: 3}) {
		t.Errorf("blocked = %+v", blocked)
	}
}

func TestMissingTopListIsAnErrorButAnEmptyOneIsNot(t *testing.T) {
	missing := newTestClient(t, respond(http.StatusOK, `{"status":"ok","response":{}}`))
	if _, err := missing.TopClients(context.Background(), 10); err == nil {
		t.Error("TopClients without a list: want an error")
	}
	if _, err := missing.TopDomains(context.Background(), 10); err == nil {
		t.Error("TopDomains without a list: want an error")
	}
	if _, err := missing.TopBlockedDomains(context.Background(), 10); err == nil {
		t.Error("TopBlockedDomains without a list: want an error")
	}

	empty := newTestClient(t, respond(http.StatusOK,
		`{"status":"ok","response":{"topClients":[],"topDomains":[],"topBlockedDomains":[]}}`))
	if clients, err := empty.TopClients(context.Background(), 10); err != nil || len(clients) != 0 {
		t.Errorf("TopClients with an empty list = %v, %v", clients, err)
	}
	if domains, err := empty.TopDomains(context.Background(), 10); err != nil || len(domains) != 0 {
		t.Errorf("TopDomains with an empty list = %v, %v", domains, err)
	}
}
