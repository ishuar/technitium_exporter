package collector

import (
	"fmt"
	"testing"
	"time"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

const (
	laptop = `technitium_client_queries_total{client_ip="192.168.1.10"}`
	phone  = `technitium_client_queries_total{client_ip="192.168.1.20"}`
	tablet = `technitium_client_queries_total{client_ip="192.168.1.30"}`

	clientsSuccess = `technitium_scrape_collector_success{collector="clients"}`
	clientsCounted = `technitium_last_counted_minute_timestamp_seconds{scope="clients"}`
	clientsMissed  = `technitium_missed_seconds_total{scope="clients"}`
)

var (
	laptopClient = technitium.TopClient{Name: "192.168.1.10", Domain: "laptop.lan"}
	phoneClient  = technitium.TopClient{Name: "192.168.1.20"}
	tabletClient = technitium.TopClient{Name: "192.168.1.30"}
)

// hits returns a copy of client with the given query count.
func hits(client technitium.TopClient, n float64) technitium.TopClient {
	client.Hits = n
	return client
}

// newClientsTest returns a collector with the clients collector enabled that
// has already made its first scrape, with minute 0 as the starting point. The
// laptop and the phone were in the last-hour list of that scrape, so their
// counters have already been sent at 0.
func newClientsTest(t *testing.T) (*fakeAPI, *Collector, *fakeClock) {
	t.Helper()
	api := &fakeAPI{
		stats:        statsOf(chartOf(run(0, 5)...)),
		lastHour:     []technitium.TopClient{laptopClient, phoneClient},
		perMinute:    map[time.Time][]technitium.TopClient{},
		perMinuteErr: map[time.Time]error{},
	}
	c, clock := newTestCollector(api, Options{Clients: true})
	scrape(t, c)
	api.lastHour = nil
	return api, c, clock
}

func TestClientMinutesAreCountedOnce(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 18, 3)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 14), hits(phoneClient, 4)}
	api.perMinute[at(2)] = []technitium.TopClient{hits(laptopClient, 3)}
	got := scrape(t, c)

	got.want(t, clientsSuccess, 1)
	got.want(t, laptop, 17)
	got.want(t, phone, 4)
	got.want(t, clientsCounted, float64(at(2).Unix()))
	if len(api.minuteRequests) != 2 || !api.minuteRequests[0].Equal(at(1)) || !api.minuteRequests[1].Equal(at(2)) {
		t.Errorf("per-minute requests = %v, want minutes 1 and 2, oldest first", api.minuteRequests)
	}

	// The same chart again: no request, nothing added.
	got = scrape(t, c)
	got.want(t, laptop, 17)
	if len(api.minuteRequests) != 2 {
		t.Errorf("per-minute requests = %d, want still 2", len(api.minuteRequests))
	}
}

func TestQuietMinutesNeedNoRequest(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 0, 0)...))
	got := scrape(t, c)

	if len(api.minuteRequests) != 0 {
		t.Errorf("per-minute requests = %v, want none for minutes without queries", api.minuteRequests)
	}
	got.want(t, clientsSuccess, 1)
	got.want(t, clientsCounted, float64(at(2).Unix()))
}

func TestFailedClientRequestOnlyDelaysTheClientCounters(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 18)...))
	api.perMinuteErr[at(1)] = errUnavailable
	got := scrape(t, c)

	// The server-wide counters do not wait for the per-client request.
	got.want(t, "technitium_up", 1)
	got.want(t, "technitium_queries_total", 18)
	got.want(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`, float64(at(1).Unix()))
	got.want(t, clientsSuccess, 0)
	got.want(t, clientsCounted, float64(at(0).Unix()))

	// The minute is counted once the request works again.
	delete(api.perMinuteErr, at(1))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 18)}
	got = scrape(t, c)
	got.want(t, clientsSuccess, 1)
	got.want(t, laptop, 18)
	got.want(t, "technitium_queries_total", 18)
	got.want(t, clientsCounted, float64(at(1).Unix()))
}

func TestCatchUpStopsAtTheFailedMinute(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 2, 3, 4)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 2)}
	api.perMinuteErr[at(2)] = errUnavailable
	api.perMinute[at(3)] = []technitium.TopClient{hits(laptopClient, 4)}
	got := scrape(t, c)

	got.want(t, laptop, 2)
	got.want(t, clientsCounted, float64(at(1).Unix()))
	if len(api.minuteRequests) != 2 {
		t.Errorf("per-minute requests = %v, want minutes 1 and 2 only", api.minuteRequests)
	}
}

// A retry must count what a first attempt would have counted: one request per
// minute, never one request for several minutes.
func TestRetryCountsTheSameClientsAsSeparateScrapes(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 2, 3)...))
	api.perMinuteErr[at(1)] = errUnavailable
	scrape(t, c)

	delete(api.perMinuteErr, at(1))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 2)}
	api.perMinute[at(2)] = []technitium.TopClient{hits(phoneClient, 3)}
	got := scrape(t, c)

	got.want(t, laptop, 2)
	got.want(t, phone, 3)
	want := []time.Time{at(1), at(1), at(2)}
	if len(api.minuteRequests) != len(want) {
		t.Fatalf("per-minute requests = %v, want %v", api.minuteRequests, want)
	}
	for i := range want {
		if !api.minuteRequests[i].Equal(want[i]) {
			t.Errorf("request %d = %v, want %v", i, api.minuteRequests[i], want[i])
		}
	}
}

func TestCatchUpIsLimitedPerScrape(t *testing.T) {
	api, c, _ := newClientsTest(t)

	totals := []float64{5}
	for n := 1; n <= 15; n++ {
		totals = append(totals, 1)
		api.perMinute[at(n)] = []technitium.TopClient{hits(laptopClient, 1)}
	}
	api.stats = statsOf(chartOf(run(0, totals...)...))

	got := scrape(t, c)
	if len(api.minuteRequests) != maxClientMinutesPerScrape {
		t.Errorf("per-minute requests = %d, want %d", len(api.minuteRequests), maxClientMinutesPerScrape)
	}
	// Running into the limit is not a failure; the lag is visible instead.
	got.want(t, clientsSuccess, 1)
	got.want(t, laptop, 10)
	got.want(t, clientsCounted, float64(at(10).Unix()))
	got.want(t, "technitium_queries_total", 15)

	got = scrape(t, c)
	got.want(t, laptop, 15)
	got.want(t, clientsCounted, float64(at(15).Unix()))
}

func TestCatchUpStopsWhenHalfTheTimeoutIsSpent(t *testing.T) {
	api, c, clock := newClientsTest(t) // timeout 8s, so the budget is 4s

	api.stats = statsOf(chartOf(run(0, 5, 1, 1, 1, 1)...))
	for n := 1; n <= 4; n++ {
		api.perMinute[at(n)] = []technitium.TopClient{hits(laptopClient, 1)}
	}
	// Every per-minute request takes 3 seconds.
	api.onMinuteRequest = func() { clock.advance(3 * time.Second) }

	got := scrape(t, c)

	// After two requests 6 seconds have passed, so no third one starts.
	if len(api.minuteRequests) != 2 {
		t.Errorf("per-minute requests = %d, want 2", len(api.minuteRequests))
	}
	got.want(t, clientsSuccess, 1)
	got.want(t, laptop, 2)
	got.want(t, "technitium_scrape_duration_seconds", 6)
}

// Technitium records clients only for answered queries and rate-limited
// drops. A minute with nothing but other dropped queries has no clients.
func TestEmptyClientListIsCorrectForAMinuteOfDroppedQueries(t *testing.T) {
	api, c, _ := newClientsTest(t)

	dropped := minute{end: at(1), total: 6, dropped: 6}
	api.stats = statsOf(chartOf(answered(at(0), 5), dropped))
	api.perMinute[at(1)] = []technitium.TopClient{}
	got := scrape(t, c)

	got.want(t, clientsSuccess, 1)
	got.want(t, clientsCounted, float64(at(1).Unix()))
}

// A minute without per-client data is reported as missed and must not hold
// up the minutes after it.
func TestEmptyClientListForAnsweredQueriesIsSkippedAsMissed(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(0, 5, 6, 7)...))
	api.perMinute[at(1)] = []technitium.TopClient{}
	api.perMinute[at(2)] = []technitium.TopClient{hits(phoneClient, 7)}
	got := scrape(t, c)

	got.want(t, clientsSuccess, 0)
	got.want(t, phone, 7)
	got.want(t, clientsCounted, float64(at(2).Unix()))
	got.want(t, clientsMissed, 60)
}

func TestUnusableClientEntryCountsNothing(t *testing.T) {
	tests := map[string]technitium.TopClient{
		"no address":    {Hits: 3},
		"negative hits": {Name: "192.168.1.10", Hits: -1},
	}
	for name, bad := range tests {
		t.Run(name, func(t *testing.T) {
			api, c, _ := newClientsTest(t)

			api.stats = statsOf(chartOf(run(0, 5, 6)...))
			api.perMinute[at(1)] = []technitium.TopClient{hits(phoneClient, 2), bad}
			got := scrape(t, c)

			got.want(t, clientsSuccess, 0)
			got.want(t, phone, 0)
			got.want(t, clientsCounted, float64(at(0).Unix()))
		})
	}
}

func TestMissedClientMinutesAreReportedOnce(t *testing.T) {
	api, c, _ := newClientsTest(t)

	api.stats = statsOf(chartOf(run(5, 1, 1)...))
	api.perMinuteErr[at(5)] = errUnavailable
	got := scrape(t, c)
	// Minutes 1 to 4 are gone. The failing request must not make the gap
	// count again with the next scrape.
	got.want(t, clientsMissed, 4*60)
	got.want(t, clientsSuccess, 0)

	got = scrape(t, c)
	got.want(t, clientsMissed, 4*60)
}

func TestNewClientIsSentAtZeroBeforeItsFirstCount(t *testing.T) {
	api, c, _ := newClientsTest(t)

	// The tablet is counted in the same scrape that first sees it.
	api.stats = statsOf(chartOf(run(0, 5, 4)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(tabletClient, 4)}
	got := scrape(t, c)
	got.want(t, tablet, 0)

	// The held-back count follows with the next scrape; the minute is not
	// requested again.
	got = scrape(t, c)
	got.want(t, tablet, 4)
	if len(api.minuteRequests) != 1 {
		t.Errorf("per-minute requests = %v, want minute 1 once", api.minuteRequests)
	}
}

func TestLastHourClientsAreSeededAtZeroAndShowRateLimiting(t *testing.T) {
	api, c, _ := newClientsTest(t)

	limited := hits(tabletClient, 40)
	limited.RateLimited = true
	api.lastHour = []technitium.TopClient{
		hits(laptopClient, 100),
		limited,
		hits(laptopClient, 1), // repeated address: sent once
	}
	got := scrape(t, c)

	// Known before its first counted minute, so Prometheus sees a 0 first.
	got.want(t, tablet, 0)
	got.want(t, `technitium_client_rate_limited{client_ip="192.168.1.10",client_name="laptop.lan"}`, 0)
	got.want(t, `technitium_client_rate_limited{client_ip="192.168.1.30",client_name=""}`, 1)

	// The gauge follows the list; the counter stays.
	api.lastHour = nil
	api.stats = statsOf(chartOf(run(0, 5, 3)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(tabletClient, 3)}
	got = scrape(t, c)
	got.absent(t, `technitium_client_rate_limited{client_ip="192.168.1.30",client_name=""}`)
	got.want(t, tablet, 3)
}

func TestFailedTopClientsRequestKeepsTheCounters(t *testing.T) {
	api, c, _ := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 6)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 6)}
	scrape(t, c)

	api.lastHourErr = errUnavailable
	api.stats = statsOf(chartOf(run(0, 5, 6, 7)...))
	got := scrape(t, c)

	got.want(t, "technitium_up", 1)
	got.want(t, clientsSuccess, 0)
	got.want(t, laptop, 6)
	got.want(t, clientsCounted, float64(at(1).Unix()))
}

func TestClientCountersSurviveAnOutage(t *testing.T) {
	api, c, _ := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 6)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 6)}
	scrape(t, c)

	api.stats, api.statsErr = nil, errUnavailable
	got := scrape(t, c)

	got.want(t, "technitium_up", 0)
	got.want(t, clientsSuccess, 0)
	got.want(t, laptop, 6)
}

func TestHostNameOfAClient(t *testing.T) {
	api, c, _ := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 1, 1, 1)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 1)}
	// A response without the host name does not remove the known one.
	api.perMinute[at(2)] = []technitium.TopClient{{Name: "192.168.1.10", Hits: 1}}
	// A new host name replaces it; the count continues.
	api.perMinute[at(3)] = []technitium.TopClient{{Name: "192.168.1.10", Domain: "desktop.lan", Hits: 1}}

	got := scrape(t, c)

	// The counter keeps its series; only the info metric changes.
	got.want(t, laptop, 3)
	got.absent(t, `technitium_client_info{client_ip="192.168.1.10",client_name="laptop.lan"}`)
	got.want(t, `technitium_client_info{client_ip="192.168.1.10",client_name="desktop.lan"}`, 1)
}

func TestIdleClientsAreRemoved(t *testing.T) {
	api, c, clock := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 1)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 1), hits(phoneClient, 1)}
	scrape(t, c)

	// The phone stays active, the laptop does not.
	clock.advance(clientIdleTimeout - time.Minute)
	api.lastHour = []technitium.TopClient{hits(phoneClient, 1)}
	got := scrape(t, c)
	got.want(t, laptop, 1)

	clock.advance(time.Minute)
	got = scrape(t, c)
	got.absent(t, laptop)
	got.want(t, phone, 1)
}

func TestClientSeriesAreCapped(t *testing.T) {
	api, c, clock := newClientsTest(t)

	const extra = 5
	var first, second []technitium.TopClient
	for n := range minClientSeriesLimit {
		first = append(first, technitium.TopClient{Name: fmt.Sprintf("10.0.%d.%d", n/250, n%250), Hits: 1})
	}
	for n := range extra {
		second = append(second, technitium.TopClient{Name: fmt.Sprintf("10.9.0.%d", n), Hits: 1})
	}
	oldest := `technitium_client_queries_total{client_ip="10.0.0.0"}`

	api.stats = statsOf(chartOf(run(0, 5, 1)...))
	api.perMinute[at(1)] = first
	got := scrape(t, c)
	got.want(t, oldest, 0)

	// Over the cap, but the counts of the first clients have not been sent:
	// they are sent before the series is removed.
	clock.advance(time.Minute)
	api.stats = statsOf(chartOf(run(0, 5, 1, 1)...))
	api.perMinute[at(2)] = second
	got = scrape(t, c)
	got.want(t, oldest, 1)
	got.absent(t, laptop)

	clock.advance(time.Minute)
	got = scrape(t, c)
	got.absent(t, oldest)

	if got := len(c.clients.series); got != minClientSeriesLimit {
		t.Errorf("client series = %d, want the cap of %d", got, minClientSeriesLimit)
	}
	// The newest clients are kept; the longest idle ones are removed.
	for _, client := range second {
		if _, ok := c.clients.series[client.Name]; !ok {
			t.Errorf("recently active client %s was removed", client.Name)
		}
	}
}

func TestClientReturningAfterTheIdleTimeoutStartsAgain(t *testing.T) {
	api, c, clock := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 1)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 1)}
	scrape(t, c)
	scrape(t, c)

	// No scrape for the whole idle time; then the address returns without
	// a host name.
	clock.advance(clientIdleTimeout)
	api.lastHour = []technitium.TopClient{{Name: laptopClient.Name}}
	got := scrape(t, c)

	got.want(t, laptop, 0)
	got.want(t, `technitium_client_info{client_ip="192.168.1.10",client_name=""}`, 1)
}

func TestUnsentCountsSurviveAReturnAfterTheIdleTimeout(t *testing.T) {
	api, c, clock := newClientsTest(t)
	api.stats = statsOf(chartOf(run(0, 5, 4)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(tabletClient, 4)}
	got := scrape(t, c)
	got.want(t, tablet, 0)

	// The next scrape comes only after the idle timeout, and the tablet is
	// back in the last-hour list: its held-back count is still sent.
	clock.advance(clientIdleTimeout)
	api.lastHour = []technitium.TopClient{tabletClient}
	got = scrape(t, c)
	got.want(t, tablet, 4)
}

func TestFailedFirstTopClientsRequestStillSetsTheStartingPoint(t *testing.T) {
	api := &fakeAPI{
		stats:        statsOf(chartOf(run(0, 5)...)),
		lastHourErr:  errUnavailable,
		perMinute:    map[time.Time][]technitium.TopClient{},
		perMinuteErr: map[time.Time]error{},
	}
	c, _ := newTestCollector(api, Options{Clients: true})
	scrape(t, c)

	api.lastHourErr = nil
	api.stats = statsOf(chartOf(run(0, 5, 2)...))
	api.perMinute[at(1)] = []technitium.TopClient{hits(laptopClient, 2)}
	got := scrape(t, c)

	got.want(t, clientsCounted, float64(at(1).Unix()))
	if len(api.minuteRequests) != 1 {
		t.Errorf("per-minute requests = %v, want minute 1", api.minuteRequests)
	}
}

func TestIdleClientsAreRemovedDuringAnOutage(t *testing.T) {
	api, c, clock := newClientsTest(t)

	api.stats, api.statsErr = nil, errUnavailable
	clock.advance(clientIdleTimeout)
	got := scrape(t, c)

	got.absent(t, laptop)
	got.absent(t, phone)
}
