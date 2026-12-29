// Package collector implements the Prometheus collector for Technitium DNS
// Server.
//
// Technitium is queried when Prometheus scrapes the exporter; there is no
// timer. Technitium only reports counts per time window, so the cumulative
// counters are built by adding every finalised minute of the last-hour chart
// exactly once.
package collector

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

const namespace = "technitium"

// serverInfoTimeout is the longest time the server information request may
// add to a scrape. It is short: the version and the start time are extra
// information, and Technitium answers without asking another server.
const serverInfoTimeout = 2 * time.Second

// API is the part of the Technitium client the collector needs.
type API interface {
	Stats(ctx context.Context) (*technitium.DashboardStats, error)
	TopClients(ctx context.Context, limit int) ([]technitium.TopClient, error)
	TopClientsForMinute(ctx context.Context, minuteEnd time.Time, limit int) ([]technitium.TopClient, error)
	TopDomains(ctx context.Context, limit int) ([]technitium.TopDomain, error)
	TopBlockedDomains(ctx context.Context, limit int) ([]technitium.TopDomain, error)
	ServerInfo(ctx context.Context) (technitium.ServerInfo, error)
	CheckForUpdate(ctx context.Context) (*technitium.UpdateCheck, error)
}

// Options configures a Collector.
type Options struct {
	// Timeout is the longest time all Technitium requests of one scrape may
	// take together.
	Timeout time.Duration

	// Clients enables the per-client metrics. They carry client IP addresses.
	Clients bool
	// ClientsLimit is the number of clients requested per minute and for the
	// last hour.
	ClientsLimit int

	// TopDomains enables the per-domain metrics. They carry queried names.
	TopDomains bool
	// TopDomainsLimit is the number of domains requested per list.
	TopDomainsLimit int

	// UpdateCheck enables the update metrics. A check makes Technitium
	// request its update server on the internet.
	UpdateCheck bool
	// UpdateCheckInterval is the time a check result is kept before a scrape
	// asks Technitium again.
	UpdateCheckInterval time.Duration
}

var (
	upDesc = prometheus.NewDesc(
		namespace+"_up",
		"Whether the last statistics request to Technitium succeeded (1) or not (0).",
		nil, nil)
	scrapeDurationDesc = prometheus.NewDesc(
		namespace+"_scrape_duration_seconds",
		"Time the exporter spent querying Technitium for this scrape.",
		nil, nil)
	collectorSuccessDesc = prometheus.NewDesc(
		namespace+"_scrape_collector_success",
		"Whether a part of the scrape succeeded (1) or not (0).",
		[]string{"collector"}, nil)

	queriesDesc = prometheus.NewDesc(
		namespace+"_queries_total",
		"DNS queries received, including dropped ones. Counted since the exporter started, from Technitium's per-minute 'Total'.",
		nil, nil)
	responsesDesc = prometheus.NewDesc(
		namespace+"_responses_total",
		"DNS responses by response code. Technitium tracks only these four codes, and dropped queries have none, so the sum can be lower than technitium_queries_total.",
		[]string{"rcode"}, nil)
	resolutionsDesc = prometheus.NewDesc(
		namespace+"_query_resolutions_total",
		"DNS queries by how they were answered. A query blocked by the upstream server is also counted here as recursive or cached.",
		[]string{"resolution"}, nil)
	blockedDesc = prometheus.NewDesc(
		namespace+"_blocked_queries_total",
		"DNS queries that were blocked, by this server or by its upstream. From Technitium's per-minute 'Blocked'.",
		nil, nil)
	droppedDesc = prometheus.NewDesc(
		namespace+"_dropped_queries_total",
		"DNS queries that were dropped without a response. From Technitium's per-minute 'Dropped'.",
		nil, nil)
	lastCountedDesc = prometheus.NewDesc(
		namespace+"_last_counted_minute_timestamp_seconds",
		"End of the last minute added to the counters, as Unix time on Technitium's clock. The counters are behind by time() minus this value.",
		[]string{"scope"}, nil)
	missedSecondsDesc = prometheus.NewDesc(
		namespace+"_missed_seconds_total",
		"Seconds of statistics that had left Technitium's last-hour chart before the exporter counted them. The queries of that time are missing from the counters.",
		[]string{"scope"}, nil)

	zonesDesc = prometheus.NewDesc(
		namespace+"_zones",
		"Number of zones hosted by the server. Technitium field 'zones'.",
		nil, nil)
	cacheEntriesDesc = prometheus.NewDesc(
		namespace+"_cache_entries",
		"Number of entries in the DNS cache. Technitium field 'cachedEntries'.",
		nil, nil)
	allowedZonesDesc = prometheus.NewDesc(
		namespace+"_allowed_zones",
		"Number of manually allowed zones. Technitium field 'allowedZones'.",
		nil, nil)
	blockedZonesDesc = prometheus.NewDesc(
		namespace+"_blocked_zones",
		"Number of manually blocked zones. Technitium field 'blockedZones'.",
		nil, nil)
	allowListZonesDesc = prometheus.NewDesc(
		namespace+"_allow_list_zones",
		"Number of zones loaded from allow lists. Technitium field 'allowListZones'.",
		nil, nil)
	blockListZonesDesc = prometheus.NewDesc(
		namespace+"_block_list_zones",
		"Number of zones loaded from block lists. Technitium field 'blockListZones'.",
		nil, nil)
	clientsLastHourDesc = prometheus.NewDesc(
		namespace+"_clients_last_hour",
		"Number of distinct clients in the last hour (rolling window). Technitium field 'totalClients'.",
		nil, nil)

	serverInfoDesc = prometheus.NewDesc(
		namespace+"_dns_server_info",
		"Version of the Technitium DNS Server. Always 1.",
		[]string{"version"}, nil)
	serverStartTimeDesc = prometheus.NewDesc(
		namespace+"_dns_server_start_time_seconds",
		"Time the Technitium DNS Server started, as Unix time on Technitium's clock. It changes when Technitium restarts.",
		nil, nil)

	clientQueriesDesc = prometheus.NewDesc(
		namespace+"_client_queries_total",
		"DNS queries per client. Only the top clients of each minute are counted (--collector.clients.limit). A new client is first sent at 0.",
		[]string{"client_ip"}, nil)
	clientInfoDesc = prometheus.NewDesc(
		namespace+"_client_info",
		"Reverse-lookup host name of a client with a query counter; empty when there is none. Always 1.",
		[]string{"client_ip", "client_name"}, nil)
	clientRateLimitedDesc = prometheus.NewDesc(
		namespace+"_client_rate_limited",
		"Whether a client of the last hour's top clients is being rate limited (1) or not (0).",
		[]string{"client_ip", "client_name"}, nil)

	domainQueriesDesc = prometheus.NewDesc(
		namespace+"_domain_queries_last_hour",
		"Answered queries per domain in the last hour (rolling window), for the most queried domains only.",
		[]string{"domain"}, nil)
	domainBlockedQueriesDesc = prometheus.NewDesc(
		namespace+"_domain_blocked_queries_last_hour",
		"Blocked queries per domain in the last hour (rolling window), for the most blocked domains only.",
		[]string{"domain"}, nil)

	updateAvailableDesc = prometheus.NewDesc(
		namespace+"_dns_server_update_available",
		"Whether the last successful update check found a newer version of Technitium (1) or not (0). Without one, latest_version equals current_version.",
		[]string{"current_version", "latest_version"}, nil)
	updateCheckSuccessDesc = prometheus.NewDesc(
		namespace+"_dns_server_update_check_success",
		"Whether the last update check succeeded (1) or not (0). It is 0 until the first check.",
		nil, nil)
	updateCheckTimestampDesc = prometheus.NewDesc(
		namespace+"_dns_server_update_check_last_timestamp_seconds",
		"Time of the last successful update check, as Unix time on the exporter's clock.",
		nil, nil)
)

// Collector collects metrics from one Technitium DNS Server.
type Collector struct {
	api    API
	logger *slog.Logger
	opts   Options
	// now is the clock; tests replace it.
	now func() time.Time

	// mu serialises scrapes: the counters below are state shared by all of
	// them.
	mu sync.Mutex
	// counted holds the server-wide counters; its end field is unused.
	counted minute
	server  progress
	clients clientCounters
	update  updateCheck
}

// New returns a collector that reads from api.
func New(api API, logger *slog.Logger, opts Options) *Collector {
	return &Collector{api: api, logger: logger, opts: opts, now: time.Now}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{
		upDesc, scrapeDurationDesc, collectorSuccessDesc,
		queriesDesc, responsesDesc, resolutionsDesc, blockedDesc, droppedDesc,
		lastCountedDesc, missedSecondsDesc,
		zonesDesc, cacheEntriesDesc, allowedZonesDesc, blockedZonesDesc,
		allowListZonesDesc, blockListZonesDesc, clientsLastHourDesc,
		serverInfoDesc, serverStartTimeDesc,
	} {
		ch <- desc
	}
	if c.opts.Clients {
		ch <- clientQueriesDesc
		ch <- clientInfoDesc
		ch <- clientRateLimitedDesc
	}
	if c.opts.TopDomains {
		ch <- domainQueriesDesc
		ch <- domainBlockedQueriesDesc
	}
	if c.opts.UpdateCheck {
		ch <- updateAvailableDesc
		ch <- updateCheckSuccessDesc
		ch <- updateCheckTimestampDesc
	}
}

// Collect implements prometheus.Collector. It queries Technitium and sends
// the metrics of one scrape.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	// The timeout starts before the wait for the lock, so a scrape queued
	// behind a slow one does not exceed its budget.
	ctx, cancel := context.WithTimeout(context.Background(), c.opts.Timeout)
	defer cancel()

	c.mu.Lock()
	defer c.mu.Unlock()

	started := c.now()

	var (
		up        bool
		minutes   []minute
		queriesOK bool
	)
	stats, err := c.api.Stats(ctx)
	if err != nil {
		c.logger.Error("Statistics request failed", "err", err)
	} else {
		up = true
		c.sendSummary(ch, stats.Summary)

		minutes, err = finalisedMinutes(stats.MainChart)
		if err != nil {
			c.logger.Error("Per-minute statistics are unusable, counters not updated", "err", err)
		} else {
			queriesOK = true
			for _, m := range c.server.pending(minutes) {
				c.counted.add(m)
				c.server.countedUntil = m.end
			}
		}
	}
	c.sendQueryCounters(ch)
	sendSuccess(ch, "queries", queriesOK)

	if c.opts.Clients {
		sendSuccess(ch, "clients", queriesOK && c.collectClients(ctx, ch, minutes, started))
		// Idle clients are removed also while Technitium is unavailable.
		c.clients.evict(c.now(), max(minClientSeriesLimit, c.opts.ClientsLimit))
		c.sendClientCounters(ch)
	}
	if c.opts.TopDomains {
		sendSuccess(ch, "top_domains", up && c.collectTopDomains(ctx, ch))
	}
	if up {
		// After the statistics requests, so that a slow answer cannot take
		// time from them.
		c.sendServerInfo(ctx, ch)
	}
	if c.opts.UpdateCheck {
		// Last, so that a slow check cannot take time from the requests above.
		c.collectUpdateCheck(ctx, ch, up)
	}

	ch <- prometheus.MustNewConstMetric(upDesc, prometheus.GaugeValue, boolValue(up))
	ch <- prometheus.MustNewConstMetric(scrapeDurationDesc, prometheus.GaugeValue,
		c.now().Sub(started).Seconds())
}

// sendSummary sends the gauges of the statistics summary. A value Technitium
// did not report is left out instead of being sent as 0.
func (c *Collector) sendSummary(ch chan<- prometheus.Metric, summary technitium.Summary) {
	for _, gauge := range []struct {
		desc  *prometheus.Desc
		value *float64
	}{
		{zonesDesc, summary.Zones},
		{cacheEntriesDesc, summary.CachedEntries},
		{allowedZonesDesc, summary.AllowedZones},
		{blockedZonesDesc, summary.BlockedZones},
		{allowListZonesDesc, summary.AllowListZones},
		{blockListZonesDesc, summary.BlockListZones},
		{clientsLastHourDesc, summary.TotalClients},
	} {
		if gauge.value != nil {
			ch <- prometheus.MustNewConstMetric(gauge.desc, prometheus.GaugeValue, *gauge.value)
		}
	}
}

// sendServerInfo sends the version and the start time of the DNS server. A
// scrape does not depend on them: a value Technitium does not tell is left
// out.
func (c *Collector) sendServerInfo(ctx context.Context, ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(ctx, serverInfoTimeout)
	defer cancel()
	info, err := c.api.ServerInfo(ctx)
	if err != nil {
		c.logger.Debug("Server information request failed", "err", err)
		return
	}
	if info.Version == "" {
		c.logger.Debug("Technitium did not report its version")
	} else {
		ch <- prometheus.MustNewConstMetric(serverInfoDesc, prometheus.GaugeValue, 1, info.Version)
	}
	if info.StartTime.IsZero() {
		c.logger.Debug("Technitium did not report its start time")
	} else {
		ch <- prometheus.MustNewConstMetric(serverStartTimeDesc, prometheus.GaugeValue,
			float64(info.StartTime.Unix()))
	}
}

// sendQueryCounters sends the server-wide counters. They are sent on every
// scrape, also while Technitium is down, so they keep their value.
func (c *Collector) sendQueryCounters(ch chan<- prometheus.Metric) {
	counter := func(desc *prometheus.Desc, value float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.CounterValue, value, labels...)
	}
	counter(queriesDesc, c.counted.total)
	counter(responsesDesc, c.counted.noError, "NOERROR")
	counter(responsesDesc, c.counted.serverFailure, "SERVFAIL")
	counter(responsesDesc, c.counted.nxDomain, "NXDOMAIN")
	counter(responsesDesc, c.counted.refused, "REFUSED")
	counter(resolutionsDesc, c.counted.authoritative, "authoritative")
	counter(resolutionsDesc, c.counted.recursive, "recursive")
	counter(resolutionsDesc, c.counted.cached, "cached")
	counter(blockedDesc, c.counted.blocked)
	counter(droppedDesc, c.counted.dropped)
	sendProgress(ch, "server", c.server)
}

// collectClients updates and sends the per-client metrics that depend on a
// working Technitium. It reports whether every request succeeded.
func (c *Collector) collectClients(ctx context.Context, ch chan<- prometheus.Metric, minutes []minute, started time.Time) bool {
	// The first usable chart sets the starting point, also when a request
	// below fails, so the minutes after it are still counted later.
	if c.clients.countedUntil.IsZero() {
		c.clients.pending(minutes)
	}

	lastHour, err := c.api.TopClients(ctx, c.opts.ClientsLimit)
	if err != nil {
		c.logger.Warn("Top clients request failed", "err", err)
		return false
	}
	if !validClients(lastHour, c.logger) {
		return false
	}

	// The last-hour list makes a client known before its first minute is
	// counted, so its counter can be sent at 0 sooner.
	now := c.now()
	seen := make(map[string]bool, len(lastHour))
	for _, client := range lastHour {
		series := c.clients.touch(client.Name, client.Domain, now)
		if seen[client.Name] {
			continue
		}
		seen[client.Name] = true
		ch <- prometheus.MustNewConstMetric(clientRateLimitedDesc, prometheus.GaugeValue,
			boolValue(client.RateLimited), client.Name, series.name)
	}

	return c.catchUp(ctx, minutes, started)
}

// sendClientCounters sends the per-client counters and their progress. The
// host name is a label of a separate info metric, so a changed name does not
// start a new counter series.
func (c *Collector) sendClientCounters(ch chan<- prometheus.Metric) {
	for ip, series := range c.clients.series {
		if series.exposed {
			series.sent = series.queries
		}
		series.exposed = true
		ch <- prometheus.MustNewConstMetric(clientQueriesDesc, prometheus.CounterValue, series.sent, ip)
		ch <- prometheus.MustNewConstMetric(clientInfoDesc, prometheus.GaugeValue, 1, ip, series.name)
	}
	sendProgress(ch, "clients", c.clients.progress)
}

// collectTopDomains sends the per-domain gauges. Both lists are sent or
// neither, so a dashboard never shows one fresh and one missing list.
func (c *Collector) collectTopDomains(ctx context.Context, ch chan<- prometheus.Metric) bool {
	queried, err := c.api.TopDomains(ctx, c.opts.TopDomainsLimit)
	if err != nil {
		c.logger.Warn("Top domains request failed", "err", err)
		return false
	}
	blocked, err := c.api.TopBlockedDomains(ctx, c.opts.TopDomainsLimit)
	if err != nil {
		c.logger.Warn("Top blocked domains request failed", "err", err)
		return false
	}
	sendDomains(ch, domainQueriesDesc, queried)
	sendDomains(ch, domainBlockedQueriesDesc, blocked)
	return true
}

// sendDomains sends one gauge per domain. Entries without a name and repeated
// names are skipped: a repeated label set would fail the whole scrape.
func sendDomains(ch chan<- prometheus.Metric, desc *prometheus.Desc, domains []technitium.TopDomain) {
	seen := make(map[string]bool, len(domains))
	for _, domain := range domains {
		if domain.Name == "" || seen[domain.Name] {
			continue
		}
		seen[domain.Name] = true
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, domain.Hits, domain.Name)
	}
}

// sendProgress sends the progress of a set of counters. The timestamp is left
// out until the first minute has been seen.
func sendProgress(ch chan<- prometheus.Metric, scope string, p progress) {
	if !p.countedUntil.IsZero() {
		ch <- prometheus.MustNewConstMetric(lastCountedDesc, prometheus.GaugeValue,
			float64(p.countedUntil.Unix()), scope)
	}
	ch <- prometheus.MustNewConstMetric(missedSecondsDesc, prometheus.CounterValue, p.missedSeconds, scope)
}

func sendSuccess(ch chan<- prometheus.Metric, collector string, ok bool) {
	ch <- prometheus.MustNewConstMetric(collectorSuccessDesc, prometheus.GaugeValue, boolValue(ok), collector)
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
