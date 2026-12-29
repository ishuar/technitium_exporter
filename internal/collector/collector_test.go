package collector

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

// mixedMinute is a minute in which every counter has a different value.
func mixedMinute(end time.Time) minute {
	return minute{
		end:   end,
		total: 20,

		noError:       12,
		serverFailure: 1,
		nxDomain:      3,
		refused:       2,

		authoritative: 4,
		recursive:     8,
		cached:        6,

		blocked: 5,
		dropped: 2,
	}
}

func TestFirstScrapeCountsNothing(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5, 7, 9)...))}
	c, _ := newTestCollector(api, Options{})

	got := scrape(t, c)

	got.want(t, "technitium_up", 1)
	got.want(t, "technitium_queries_total", 0)
	got.want(t, `technitium_responses_total{rcode="NOERROR"}`, 0)
	// The starting point is the newest finalised minute.
	got.want(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`, float64(at(2).Unix()))
	got.want(t, `technitium_missed_seconds_total{scope="server"}`, 0)
}

func TestEachFinalisedMinuteIsCountedOnce(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5, 7, 9)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)

	// One minute later the chart has moved on by one finalised minute.
	api.stats = statsOf(chartOf(run(1, 7, 9, 11)...))
	got := scrape(t, c)
	got.want(t, "technitium_queries_total", 11)

	// Scraping the same chart again adds nothing.
	got = scrape(t, c)
	got.want(t, "technitium_queries_total", 11)

	// Three minutes later, three more minutes are added in one scrape.
	api.stats = statsOf(chartOf(run(4, 1, 2, 4)...))
	got = scrape(t, c)
	got.want(t, "technitium_queries_total", 18)
	got.want(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`, float64(at(6).Unix()))
	got.want(t, `technitium_missed_seconds_total{scope="server"}`, 0)
}

func TestEveryCounterComesFromItsOwnDataset(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 1)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)

	api.stats = statsOf(chartOf(answered(at(0), 1), mixedMinute(at(1))))
	got := scrape(t, c)

	got.want(t, "technitium_queries_total", 20)
	got.want(t, `technitium_responses_total{rcode="NOERROR"}`, 12)
	got.want(t, `technitium_responses_total{rcode="SERVFAIL"}`, 1)
	got.want(t, `technitium_responses_total{rcode="NXDOMAIN"}`, 3)
	got.want(t, `technitium_responses_total{rcode="REFUSED"}`, 2)
	got.want(t, `technitium_query_resolutions_total{resolution="authoritative"}`, 4)
	got.want(t, `technitium_query_resolutions_total{resolution="recursive"}`, 8)
	got.want(t, `technitium_query_resolutions_total{resolution="cached"}`, 6)
	got.want(t, "technitium_blocked_queries_total", 5)
	got.want(t, "technitium_dropped_queries_total", 2)
}

// Technitium reports 0 for the newest minute until it has finalised it. That
// entry must not be counted, or the minute's queries would be lost.
func TestNewestChartEntryIsNotCountedUntilItIsFinalised(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5, 7)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)

	// Minute 2 is the newest entry and still reads 0.
	notFinalised := chartOf(run(0, 5, 7)...)
	api.stats = statsOf(notFinalised)
	got := scrape(t, c)
	got.want(t, "technitium_queries_total", 0)
	got.want(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`, float64(at(1).Unix()))

	// The next chart shows its real value.
	api.stats = statsOf(chartOf(run(0, 5, 7, 13)...))
	got = scrape(t, c)
	got.want(t, "technitium_queries_total", 13)
}

func TestMinutesThatLeftTheChartAreReportedAsMissed(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5, 7, 9)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c) // counted until minute 2

	// The exporter was not scraped for a long time: the chart now starts at
	// minute 10, so minutes 3 to 9 can no longer be counted.
	api.stats = statsOf(chartOf(run(10, 1, 2, 4)...))
	got := scrape(t, c)
	got.want(t, "technitium_queries_total", 7)
	got.want(t, `technitium_missed_seconds_total{scope="server"}`, 7*60)

	// The gap is reported once, not on every scrape.
	got = scrape(t, c)
	got.want(t, `technitium_missed_seconds_total{scope="server"}`, 7*60)
}

func TestCountersKeepTheirValueWhileTechnitiumIsDown(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)
	api.stats = statsOf(chartOf(run(0, 5, 7)...))
	scrape(t, c)

	api.stats, api.statsErr = nil, errUnavailable
	got := scrape(t, c)

	got.want(t, "technitium_up", 0)
	got.want(t, `technitium_scrape_collector_success{collector="queries"}`, 0)
	got.want(t, "technitium_queries_total", 7)
	got.want(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`, float64(at(1).Unix()))
	// Values read from Technitium are not served stale.
	got.absent(t, "technitium_zones")
	got.absent(t, "technitium_cache_entries")
	got.absent(t, "technitium_clients_last_hour")

	// After the outage the minutes that are still in the chart are counted.
	api.stats, api.statsErr = statsOf(chartOf(run(0, 5, 7, 9, 11)...)), nil
	got = scrape(t, c)
	got.want(t, "technitium_up", 1)
	got.want(t, "technitium_queries_total", 27)
	got.want(t, "technitium_zones", 2)
}

func TestDownBeforeTheFirstSuccessfulScrape(t *testing.T) {
	c, _ := newTestCollector(&fakeAPI{statsErr: errUnavailable}, Options{})

	got := scrape(t, c)

	got.want(t, "technitium_up", 0)
	got.want(t, "technitium_queries_total", 0)
	got.absent(t, `technitium_last_counted_minute_timestamp_seconds{scope="server"}`)
}

func TestUnusableChartCountsNothing(t *testing.T) {
	good := chartOf(run(0, 5, 7, 9)...)

	tests := map[string]func(*technitium.Chart){
		"no labels": func(c *technitium.Chart) { c.Labels = nil },
		"label is not a timestamp": func(c *technitium.Chart) {
			c.Labels[1] = "10:01"
		},
		"labels out of order": func(c *technitium.Chart) {
			c.Labels[0], c.Labels[1] = c.Labels[1], c.Labels[0]
		},
		"dataset shorter than the labels": func(c *technitium.Chart) {
			c.Datasets[0].Data = c.Datasets[0].Data[:2]
		},
		"required dataset missing": func(c *technitium.Chart) {
			c.Datasets = c.Datasets[1:] // drops "Total"
		},
		"negative value": func(c *technitium.Chart) {
			c.Datasets[1].Data[2] = -1
		},
	}
	for name, breakChart := range tests {
		t.Run(name, func(t *testing.T) {
			api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...))}
			c, _ := newTestCollector(api, Options{})
			scrape(t, c)

			// Copy the chart deeply enough for the test to change it.
			broken := technitium.Chart{Labels: append([]string{}, good.Labels...)}
			for _, dataset := range good.Datasets {
				broken.Datasets = append(broken.Datasets, technitium.Dataset{
					Label: dataset.Label,
					Data:  append([]float64{}, dataset.Data...),
				})
			}
			breakChart(&broken)
			api.stats = statsOf(broken)
			got := scrape(t, c)

			// Technitium answered, so it is up, but nothing is counted.
			got.want(t, "technitium_up", 1)
			got.want(t, `technitium_scrape_collector_success{collector="queries"}`, 0)
			got.want(t, "technitium_queries_total", 0)
			got.want(t, "technitium_zones", 2)

			// A usable chart is counted again from where counting stopped.
			api.stats = statsOf(good)
			got = scrape(t, c)
			got.want(t, `technitium_scrape_collector_success{collector="queries"}`, 1)
			got.want(t, "technitium_queries_total", 16)
		})
	}
}

func TestChartWithoutDroppedDatasetIsAccepted(t *testing.T) {
	withoutDropped := func(minutes ...minute) technitium.Chart {
		chart := chartOf(minutes...)
		var kept []technitium.Dataset
		for _, dataset := range chart.Datasets {
			if dataset.Label != "Dropped" {
				kept = append(kept, dataset)
			}
		}
		chart.Datasets = kept
		return chart
	}
	api := &fakeAPI{stats: statsOf(withoutDropped(run(0, 5)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)

	api.stats = statsOf(withoutDropped(run(0, 5, 7)...))
	got := scrape(t, c)

	got.want(t, `technitium_scrape_collector_success{collector="queries"}`, 1)
	got.want(t, "technitium_queries_total", 7)
	got.want(t, "technitium_dropped_queries_total", 0)
}

func TestUnreportedSummaryFieldsAreLeftOut(t *testing.T) {
	stats := statsOf(chartOf(run(0, 5)...))
	stats.Summary.AllowListZones = nil
	stats.Summary.BlockListZones = new(float64(0))
	c, _ := newTestCollector(&fakeAPI{stats: stats}, Options{})

	got := scrape(t, c)

	got.absent(t, "technitium_allow_list_zones")
	got.want(t, "technitium_block_list_zones", 0)
}

func TestOptionalCollectorsAreOffByDefault(t *testing.T) {
	api := &fakeAPI{
		stats:    statsOf(chartOf(run(0, 5)...)),
		lastHour: []technitium.TopClient{{Name: "192.168.1.10", Hits: 5}},
		domains:  []technitium.TopDomain{{Name: "example.org", Hits: 5}},
	}
	c, _ := newTestCollector(api, Options{})

	got := scrape(t, c)

	for series := range got {
		for _, private := range []string{"client", "domain"} {
			if strings.Contains(series, private) && series != "technitium_clients_last_hour" {
				t.Errorf("%s is exported although the optional collectors are off", series)
			}
		}
	}
	got.absent(t, `technitium_scrape_collector_success{collector="clients"}`)
	got.absent(t, `technitium_scrape_collector_success{collector="top_domains"}`)

	// The update check makes Technitium call the internet.
	for series := range got {
		if strings.Contains(series, "update") {
			t.Errorf("%s is exported although the update check is off", series)
		}
	}
	if api.updateCheckRequests != 0 {
		t.Errorf("update checks = %d although the update check is off", api.updateCheckRequests)
	}
}

func TestTopDomains(t *testing.T) {
	api := &fakeAPI{
		stats: statsOf(chartOf(run(0, 5)...)),
		domains: []technitium.TopDomain{
			{Name: "example.org", Hits: 42},
			{Name: "example.net", Hits: 7},
			{Name: "example.org", Hits: 1}, // repeated name: skipped
			{Name: "", Hits: 3},            // no name: skipped
		},
		blocked: []technitium.TopDomain{{Name: "ads.example", Hits: 9}},
	}
	c, _ := newTestCollector(api, Options{TopDomains: true})

	got := scrape(t, c)

	got.want(t, `technitium_scrape_collector_success{collector="top_domains"}`, 1)
	got.want(t, `technitium_domain_queries_last_hour{domain="example.org"}`, 42)
	got.want(t, `technitium_domain_queries_last_hour{domain="example.net"}`, 7)
	got.want(t, `technitium_domain_blocked_queries_last_hour{domain="ads.example"}`, 9)

	// Domains that left the list are gone with the next scrape.
	api.domains = []technitium.TopDomain{{Name: "example.net", Hits: 8}}
	got = scrape(t, c)
	got.absent(t, `technitium_domain_queries_last_hour{domain="example.org"}`)
	got.want(t, `technitium_domain_queries_last_hour{domain="example.net"}`, 8)
}

func TestTopDomainsAreAllOrNothing(t *testing.T) {
	api := &fakeAPI{
		stats:      statsOf(chartOf(run(0, 5)...)),
		domains:    []technitium.TopDomain{{Name: "example.org", Hits: 42}},
		blockedErr: errUnavailable,
	}
	c, _ := newTestCollector(api, Options{TopDomains: true})

	got := scrape(t, c)

	got.want(t, "technitium_up", 1)
	got.want(t, `technitium_scrape_collector_success{collector="top_domains"}`, 0)
	got.absent(t, `technitium_domain_queries_last_hour{domain="example.org"}`)
}

func TestMetricsFollowThePrometheusNamingRules(t *testing.T) {
	api := &fakeAPI{
		stats:     statsOf(chartOf(run(0, 5)...)),
		lastHour:  []technitium.TopClient{{Name: "192.168.1.10", Domain: "laptop.lan", Hits: 5}},
		domains:   []technitium.TopDomain{{Name: "example.org", Hits: 5}},
		blocked:   []technitium.TopDomain{{Name: "ads.example", Hits: 2}},
		version:   "15.6.2",
		startTime: at(-90),
		updateCheck: &technitium.UpdateCheck{
			UpdateAvailable: true, CurrentVersion: "15.6.2", UpdateVersion: "15.7",
		},
	}
	c, _ := newTestCollector(api, Options{Clients: true, TopDomains: true, UpdateCheck: true})

	problems, err := testutil.CollectAndLint(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range problems {
		t.Errorf("%s: %s", problem.Metric, problem.Text)
	}
}

func TestDescribeMatchesTheEnabledCollectors(t *testing.T) {
	count := func(opts Options) int {
		c, _ := newTestCollector(&fakeAPI{}, opts)
		ch := make(chan *prometheus.Desc, 100)
		c.Describe(ch)
		return len(ch)
	}
	if got := count(Options{}); got != 19 {
		t.Errorf("default descriptions = %d, want 19", got)
	}
	if got := count(Options{Clients: true, TopDomains: true, UpdateCheck: true}); got != 27 {
		t.Errorf("descriptions with every collector = %d, want 27", got)
	}
}

// Prometheus may scrape from several servers at once. Run with -race.
func TestConcurrentScrapesCountEachMinuteOnce(t *testing.T) {
	api := &fakeAPI{stats: statsOf(chartOf(run(0, 5)...))}
	c, _ := newTestCollector(api, Options{})
	scrape(t, c)
	api.stats = statsOf(chartOf(run(0, 5, 7, 9)...))

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			registry := prometheus.NewPedanticRegistry()
			registry.MustRegister(c)
			if _, err := registry.Gather(); err != nil {
				t.Errorf("scrape failed: %v", err)
			}
		})
	}
	wg.Wait()

	scrape(t, c).want(t, "technitium_queries_total", 16)
}

func TestGoldenOutput(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		api := &fakeAPI{stats: statsOf(chartOf(run(0, 1)...)), version: "15.6.2", startTime: at(-90)}
		c, _ := newTestCollector(api, Options{})
		scrape(t, c)
		api.stats = statsOf(chartOf(answered(at(0), 1), mixedMinute(at(1))))
		goldenScrape(t, c, "default.prom")
	})

	t.Run("all collectors", func(t *testing.T) {
		api := &fakeAPI{
			stats: statsOf(chartOf(run(0, 1)...)),
			lastHour: []technitium.TopClient{
				{Name: "192.168.1.10", Domain: "laptop.lan", Hits: 14},
				{Name: "192.168.1.20", Hits: 4, RateLimited: true},
			},
			perMinute: map[time.Time][]technitium.TopClient{
				at(1): {
					{Name: "192.168.1.10", Domain: "laptop.lan", Hits: 14},
					{Name: "192.168.1.20", Hits: 4},
				},
			},
			domains:   []technitium.TopDomain{{Name: "example.org", Hits: 42}},
			blocked:   []technitium.TopDomain{{Name: "ads.example", Hits: 9}},
			version:   "15.6.2",
			startTime: at(-90),
			updateCheck: &technitium.UpdateCheck{
				UpdateAvailable: true, CurrentVersion: "15.6.2", UpdateVersion: "15.7",
			},
		}
		c, _ := newTestCollector(api, Options{Clients: true, TopDomains: true, UpdateCheck: true})
		scrape(t, c)
		api.stats = statsOf(chartOf(answered(at(0), 1), mixedMinute(at(1))))
		goldenScrape(t, c, "all_collectors.prom")
	})

	t.Run("technitium down", func(t *testing.T) {
		api := &fakeAPI{statsErr: errUnavailable}
		c, _ := newTestCollector(api, Options{Clients: true, TopDomains: true, UpdateCheck: true})
		goldenScrape(t, c, "down.prom")
	})
}
