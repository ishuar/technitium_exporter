package collector

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

const (
	updateAvailable = `technitium_dns_server_update_available{current_version="15.6.2",latest_version="15.7"}`
	updateSuccess   = "technitium_dns_server_update_check_success"
	updateLastCheck = "technitium_dns_server_update_check_last_timestamp_seconds"
)

// newerVersion is the answer of a check that found an update.
func newerVersion() *technitium.UpdateCheck {
	return &technitium.UpdateCheck{UpdateAvailable: true, CurrentVersion: "15.6.2", UpdateVersion: "15.7"}
}

func TestServerInfo(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), version: "15.6.2"}
	c, _ := newTestCollector(api, Options{})

	got := scrape(t, c)
	got.want(t, `technitium_dns_server_info{version="15.6.2"}`, 1)

	// After an upgrade the old version is gone with the next scrape.
	api.version = "15.7"
	got = scrape(t, c)
	got.want(t, `technitium_dns_server_info{version="15.7"}`, 1)
	got.absent(t, `technitium_dns_server_info{version="15.6.2"}`)
}

const serverStartTime = "technitium_dns_server_start_time_seconds"

func TestServerStartTime(t *testing.T) {
	started := time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC)
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), version: "15.6.2", startTime: started}
	c, _ := newTestCollector(api, Options{})

	got := scrape(t, c)
	got.want(t, serverStartTime, float64(started.Unix()))

	// A restart of Technitium shows as a new value.
	restarted := started.Add(3 * time.Hour)
	api.startTime = restarted
	got = scrape(t, c)
	got.want(t, serverStartTime, float64(restarted.Unix()))
}

// The version and the start time do not depend on each other: Technitium
// may report one without the other.
func TestServerVersionAndStartTimeAreSentIndependently(t *testing.T) {
	started := time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC)

	t.Run("version without a start time", func(t *testing.T) {
		api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), version: "15.6.2"}
		c, _ := newTestCollector(api, Options{})

		got := scrape(t, c)

		got.want(t, `technitium_dns_server_info{version="15.6.2"}`, 1)
		got.absent(t, serverStartTime)
	})
	t.Run("start time without a version", func(t *testing.T) {
		api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), startTime: started}
		c, _ := newTestCollector(api, Options{})

		got := scrape(t, c)

		got.want(t, serverStartTime, float64(started.Unix()))
		for series := range got {
			if strings.HasPrefix(series, "technitium_dns_server_info") {
				t.Errorf("%s is exported although the version is unknown", series)
			}
		}
	})
}

func TestScrapeDoesNotDependOnTheServerInfo(t *testing.T) {
	tests := map[string]*fakeAPI{
		"request fails":        {serverInfoErr: errUnavailable},
		"version not reported": {version: ""},
	}
	for name, api := range tests {
		t.Run(name, func(t *testing.T) {
			api.stats = statsOf(chartOf(run(0, 5)...))
			c, _ := newTestCollector(api, Options{})

			got := scrape(t, c)

			got.want(t, "technitium_up", 1)
			got.want(t, `technitium_scrape_collector_success{collector="queries"}`, 1)
			got.want(t, "technitium_zones", 2)
			got.absent(t, serverStartTime)
			for series := range got {
				if strings.HasPrefix(series, "technitium_dns_server_info") {
					t.Errorf("%s is exported although the version is unknown", series)
				}
			}
		})
	}
}

func TestServerInfoIsNotRequestedWhileTechnitiumIsDown(t *testing.T) {
	api := &fakeAPI{statsErr: errUnavailable, version: "15.6.2"}
	c, _ := newTestCollector(api, Options{})

	got := scrape(t, c)

	got.absent(t, `technitium_dns_server_info{version="15.6.2"}`)
	if api.serverInfoRequests != 0 {
		t.Errorf("server information requests = %d, want 0 while Technitium is down", api.serverInfoRequests)
	}
}

// hang answers a request only when its time is over, as a server that does
// not respond.
func hang(ctx context.Context) { <-ctx.Done() }

// The version and the start time are extra information. A Technitium that
// does not answer the server information request must not cost the other
// requests of the scrape their time.
func TestHangingServerInfoRequestDoesNotFailTheOtherRequests(t *testing.T) {
	api := &fakeAPI{
		stats:        statsOf(chartOf(run(0, 5)...)),
		domains:      []technitium.TopDomain{{Name: "example.com", Hits: 3}},
		onServerInfo: hang,
	}
	c, _ := newTestCollector(api, Options{TopDomains: true, Timeout: 50 * time.Millisecond})

	got := scrape(t, c)

	got.want(t, "technitium_up", 1)
	got.want(t, `technitium_scrape_collector_success{collector="top_domains"}`, 1)
	got.want(t, `technitium_domain_queries_last_hour{domain="example.com"}`, 3)
}

// The server information request runs inside a scrape, before the update
// check, so it must not be able to use the scrape's whole time.
func TestServerInfoRequestHasItsOwnTimeLimit(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), version: "15.6.2"}
	var left time.Duration
	api.onServerInfo = func(ctx context.Context) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("the server information request has no deadline")
		}
		left = time.Until(deadline)
	}
	c, _ := newTestCollector(api, Options{Timeout: time.Minute})

	scrape(t, c)

	if left <= 0 || left > serverInfoTimeout {
		t.Errorf("time left for the server information request = %v, want at most %v", left, serverInfoTimeout)
	}
}

// A check makes Technitium call the internet, so scrapes share one result
// until the interval has passed.
func TestUpdateCheckIsKeptForTheInterval(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), updateCheck: newerVersion()}
	c, clock := newTestCollector(api, Options{UpdateCheck: true, UpdateCheckInterval: time.Hour})
	firstCheck := clock.Now()

	got := scrape(t, c)
	got.want(t, updateAvailable, 1)
	got.want(t, updateSuccess, 1)
	got.want(t, updateLastCheck, float64(firstCheck.Unix()))

	// Scrapes inside the interval send the kept result.
	for range 3 {
		clock.advance(15 * time.Second)
		scrape(t, c)
	}
	clock.advance(time.Hour - time.Minute)
	got = scrape(t, c)
	if api.updateCheckRequests != 1 {
		t.Fatalf("update checks = %d, want 1 inside the interval", api.updateCheckRequests)
	}
	got.want(t, updateAvailable, 1)
	got.want(t, updateLastCheck, float64(firstCheck.Unix()))

	// The first scrape after the interval asks again. Technitium was
	// upgraded in the meantime.
	clock.advance(time.Minute)
	api.updateCheck = &technitium.UpdateCheck{CurrentVersion: "15.7", UpdateVersion: "15.7"}
	got = scrape(t, c)
	if api.updateCheckRequests != 2 {
		t.Fatalf("update checks = %d, want 2 after the interval", api.updateCheckRequests)
	}
	got.want(t, `technitium_dns_server_update_available{current_version="15.7",latest_version="15.7"}`, 0)
	got.absent(t, updateAvailable)
	got.want(t, updateSuccess, 1)
	got.want(t, updateLastCheck, float64(clock.Now().Unix()))
}

func TestFailedUpdateCheckKeepsTheLastResult(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), updateCheck: newerVersion()}
	c, clock := newTestCollector(api, Options{UpdateCheck: true, UpdateCheckInterval: time.Hour})
	scrape(t, c)
	lastSuccess := clock.Now()

	clock.advance(time.Hour)
	api.updateCheck, api.updateCheckErr = nil, errUnavailable
	got := scrape(t, c)

	// The scrape itself is not affected.
	got.want(t, "technitium_up", 1)
	got.want(t, "technitium_zones", 2)
	got.want(t, updateSuccess, 0)
	got.want(t, updateAvailable, 1)
	got.want(t, updateLastCheck, float64(lastSuccess.Unix()))

	// A failed check is not repeated on every scrape either.
	clock.advance(15 * time.Second)
	got = scrape(t, c)
	if api.updateCheckRequests != 2 {
		t.Fatalf("update checks = %d, want 2: a failed check waits for the interval", api.updateCheckRequests)
	}
	got.want(t, updateSuccess, 0)

	// The next check works again.
	clock.advance(time.Hour)
	api.updateCheck, api.updateCheckErr = newerVersion(), nil
	got = scrape(t, c)
	got.want(t, updateSuccess, 1)
	got.want(t, updateAvailable, 1)
	got.want(t, updateLastCheck, float64(clock.Now().Unix()))
}

func TestUpdateCheckThatNeverSucceededSendsNoResult(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), updateCheckErr: errUnavailable}
	c, _ := newTestCollector(api, Options{UpdateCheck: true})

	got := scrape(t, c)

	got.want(t, "technitium_up", 1)
	got.want(t, updateSuccess, 0)
	got.absent(t, updateLastCheck)
	got.absent(t, updateAvailable)
}

func TestUpdateCheckWaitsUntilTechnitiumIsUp(t *testing.T) {
	api := &fakeAPI{statsErr: errUnavailable, updateCheck: newerVersion()}
	c, clock := newTestCollector(api, Options{UpdateCheck: true})

	got := scrape(t, c)
	got.want(t, updateSuccess, 0)
	if api.updateCheckRequests != 0 {
		t.Fatalf("update checks = %d, want 0 while Technitium is down", api.updateCheckRequests)
	}

	// The outage did not use up the interval.
	clock.advance(15 * time.Second)
	api.stats, api.statsErr = statsOf(chartOf(run(0, 5)...)), nil
	got = scrape(t, c)
	got.want(t, updateSuccess, 1)
	got.want(t, updateAvailable, 1)
}

// A check runs inside a scrape, so it must not be able to use the scrape's
// whole time.
func TestUpdateCheckHasItsOwnTimeLimit(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...)), updateCheck: newerVersion()}
	var left time.Duration
	api.onUpdateCheck = func(ctx context.Context) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("the update check has no deadline")
		}
		left = time.Until(deadline)
	}
	c, _ := newTestCollector(api, Options{UpdateCheck: true, Timeout: time.Minute})

	scrape(t, c)

	if left <= 0 || left > updateCheckTimeout {
		t.Errorf("time left for the update check = %v, want at most %v", left, updateCheckTimeout)
	}
}

// A scrape that ran out of time cannot ask Technitium. That is not a failed
// check, so the next scrape makes it instead of waiting for the interval.
func TestScrapeThatRanOutOfTimeDoesNotUseUpTheUpdateCheck(t *testing.T) {
	api := &fakeAPI{
		stats:        statsOf(chartOf(run(0, 5)...)),
		updateCheck:  newerVersion(),
		onServerInfo: hang,
	}
	c, clock := newTestCollector(api, Options{UpdateCheck: true, Timeout: 50 * time.Millisecond})

	scrape(t, c)
	if api.updateCheckRequests != 0 {
		t.Fatalf("update checks = %d, want 0 after the scrape ran out of time", api.updateCheckRequests)
	}

	clock.advance(15 * time.Second)
	api.onServerInfo = nil
	got := scrape(t, c)

	got.want(t, updateSuccess, 1)
	got.want(t, updateAvailable, 1)
}
