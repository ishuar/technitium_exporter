package collector

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

const (
	// maxClientMinutesPerScrape limits the per-minute requests of one scrape.
	// Normally one minute is pending. After an outage up to an hour is; the
	// rest is counted by the following scrapes.
	maxClientMinutesPerScrape = 10

	// clientIdleTimeout is how long a client may be inactive before its
	// series is removed.
	clientIdleTimeout = 24 * time.Hour

	// minClientSeriesLimit is the lowest value of the cap on client series.
	minClientSeriesLimit = 500
)

// clientSeries is the query counter of one client IP address.
type clientSeries struct {
	// name is the reverse-lookup host name; empty when there is none.
	name       string
	queries    float64
	lastActive time.Time
	// exposed is set once the series has been sent. Until then it is sent
	// at 0 and its queries are held back, so Prometheus sees the series start
	// at 0 and rate() and increase() include its first queries.
	exposed bool
	// sent is the value last sent. A series whose queries differ from it has
	// counts that were never sent and is not evicted yet.
	sent float64
}

// clientCounters holds the per-client counters and their progress. They have
// their own progress because they need one more request per minute than the
// server-wide counters, and that request can fail on its own.
type clientCounters struct {
	progress
	series map[string]*clientSeries
}

// touch returns the series of a client, creating it at 0 if needed, and marks
// the client as active. A host name that is missing from one response does
// not replace a known one. A series that has been idle for clientIdleTimeout
// starts again at 0, as if it had been evicted before, unless it has counts
// that were never sent: like evict, it keeps those and continues.
func (c *clientCounters) touch(ip, name string, now time.Time) *clientSeries {
	if c.series == nil {
		c.series = make(map[string]*clientSeries)
	}
	series, ok := c.series[ip]
	if !ok || (series.queries == series.sent && now.Sub(series.lastActive) >= clientIdleTimeout) {
		series = &clientSeries{}
		c.series[ip] = series
	}
	if name != "" {
		series.name = name
	}
	series.lastActive = now
	return series
}

// evict removes clients that have been idle for clientIdleTimeout, then the
// longest idle ones above limit. A removed client that returns starts again
// at 0, which Prometheus treats as a counter reset.
//
// A series with counts that have not been sent yet is kept until they are, so
// the cap can be exceeded by the clients counted in the last two scrapes.
func (c *clientCounters) evict(now time.Time, limit int) {
	for ip, series := range c.series {
		if series.queries == series.sent && now.Sub(series.lastActive) >= clientIdleTimeout {
			delete(c.series, ip)
		}
	}
	excess := len(c.series) - limit
	if excess <= 0 {
		return
	}
	ips := make([]string, 0, len(c.series))
	for ip, series := range c.series {
		if series.queries == series.sent {
			ips = append(ips, ip)
		}
	}
	excess = min(excess, len(ips))
	sort.Slice(ips, func(i, j int) bool {
		a, b := c.series[ips[i]], c.series[ips[j]]
		if !a.lastActive.Equal(b.lastActive) {
			return a.lastActive.Before(b.lastActive)
		}
		return ips[i] < ips[j]
	})
	for _, ip := range ips[:excess] {
		delete(c.series, ip)
	}
}

// catchUp adds the pending minutes to the per-client counters, oldest first.
//
// Every minute with queries is fetched with its own request, also when several
// minutes are pending. The top-N cut (limit) is then always applied per
// minute, so a retry counts the same clients as a first attempt would have.
// Clients outside the top N of a minute are not counted for that minute.
//
// It stops at the first minute whose request fails and reports false. It also
// stops after maxClientMinutesPerScrape requests or once half the timeout has
// been spent; the remaining minutes are counted by later scrapes.
func (c *Collector) catchUp(ctx context.Context, minutes []minute, started time.Time) bool {
	pending := c.clients.pending(minutes)
	requests := 0
	ok := true
	for i, m := range pending {
		if m.total > 0 {
			if requests >= maxClientMinutesPerScrape ||
				(requests > 0 && c.now().Sub(started) >= c.opts.Timeout/2) {
				c.logger.Info("Per-client catch-up continues with the next scrape",
					"pending_minutes", len(pending)-i)
				return ok
			}
			requests++

			clients, err := c.api.TopClientsForMinute(ctx, m.end, c.opts.ClientsLimit)
			if err != nil {
				c.logger.Warn("Per-client request failed, the minute stays pending",
					"minute_end", m.end, "pending_minutes", len(pending)-i, "err", err)
				return false
			}
			if !validClients(clients, c.logger) {
				return false
			}
			// Only answered queries and rate-limited drops are recorded
			// per client. An empty list is correct for a minute with nothing
			// but other dropped queries. Otherwise Technitium has no
			// per-client data for the minute, and a retry would get the same
			// answer: the minute is reported as missed and not retried, so
			// it cannot hold up the minutes after it.
			if len(clients) == 0 && m.total > m.dropped {
				c.logger.Warn("No per-client data for a minute with queries, the minute is skipped",
					"minute_end", m.end)
				c.clients.missedSeconds += 60
				ok = false
			}
			now := c.now()
			for _, client := range clients {
				c.clients.touch(client.Name, client.Domain, now).queries += client.Hits
			}
		}
		c.clients.countedUntil = m.end
	}
	return ok
}

// validClients reports whether every entry has an IP address and a usable
// query count.
func validClients(clients []technitium.TopClient, logger *slog.Logger) bool {
	for _, client := range clients {
		if client.Name == "" || client.Hits < 0 {
			logger.Warn("Unusable per-client entry", "client", client.Name, "hits", client.Hits)
			return false
		}
	}
	return true
}
