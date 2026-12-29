package collector

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

// updateCheckTimeout is the longest time an update check may add to a scrape.
const updateCheckTimeout = 5 * time.Second

// updateCheck holds the result of Technitium's update check between scrapes.
//
// A check makes Technitium request its update server on the internet, so the
// exporter does not ask on every scrape: a result is kept for
// Options.UpdateCheckInterval, and the first scrape after that asks again.
// There is no timer; see docs/design.md.
type updateCheck struct {
	// attempted is the time of the last check, successful or not.
	attempted time.Time
	// ok is whether the last check succeeded.
	ok bool
	// succeeded is the time of the last successful check.
	succeeded time.Time
	// result is the answer of the last successful check.
	result technitium.UpdateCheck
}

// due reports whether the kept result is old enough to ask again. A failed
// check also waits for the interval: it can cost a scrape updateCheckTimeout.
func (u *updateCheck) due(now time.Time, interval time.Duration) bool {
	return u.attempted.IsZero() || now.Sub(u.attempted) >= interval
}

// collectUpdateCheck renews the update check when it is due and sends the
// update metrics. A failed check keeps the result of the last successful one.
func (c *Collector) collectUpdateCheck(ctx context.Context, ch chan<- prometheus.Metric, up bool) {
	// While Technitium is down the check is not tried, so the first scrape
	// after the outage makes it. The same holds for a scrape that has run out
	// of time: it cannot ask Technitium, so it must not count as a check.
	now := c.now()
	if up && ctx.Err() == nil && c.update.due(now, c.opts.UpdateCheckInterval) {
		c.update.attempted = now
		result, err := c.checkForUpdate(ctx)
		c.update.ok = err == nil
		if err != nil {
			c.logger.Warn("Update check failed", "err", err)
		} else {
			c.update.succeeded = now
			c.update.result = *result
		}
	}

	ch <- prometheus.MustNewConstMetric(updateCheckSuccessDesc, prometheus.GaugeValue, boolValue(c.update.ok))
	if c.update.succeeded.IsZero() {
		return
	}
	ch <- prometheus.MustNewConstMetric(updateCheckTimestampDesc, prometheus.GaugeValue,
		float64(c.update.succeeded.Unix()))
	ch <- prometheus.MustNewConstMetric(updateAvailableDesc, prometheus.GaugeValue,
		boolValue(c.update.result.UpdateAvailable),
		c.update.result.CurrentVersion, c.update.result.UpdateVersion)
}

func (c *Collector) checkForUpdate(ctx context.Context) (*technitium.UpdateCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, updateCheckTimeout)
	defer cancel()
	return c.api.CheckForUpdate(ctx)
}
